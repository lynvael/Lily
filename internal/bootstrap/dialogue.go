package bootstrap

import (
	"context"
	"errors"
	"fmt"
	"time"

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
		// ReplyConversationCreated's Exchange snapshot is text-UI-only: voice
		// follows the move metadata and reads artifacts through live events or
		// Messages. Reasoning/tool/activity events are bridged so the voice UI
		// path can deliver them live without storing payloads in the voice spool.
		mapped := voiceports.DialogueEvent{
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
			ActivityEntries:      dialogueActivityEntries(ev.ActivityEntries),
			ActivityRounds:       dialogueActivityRounds(ev.ActivityRounds),
			Speech:               dialogueSpeech(ev.Speech),
		}
		if ev.Kind == conversationapp.ReplyReasoning {
			mapped.Reasoning = ev.Reasoning
		}
		if ev.Kind == conversationapp.ReplyToolCall {
			if ev.ToolCall == nil {
				if len(mapped.ActivityEntries) == 0 && len(mapped.ActivityRounds) == 0 &&
					mapped.Speech == nil {
					continue
				}
			} else {
				call := dialogueToolCall(*ev.ToolCall)
				mapped.ToolCall = &call
			}
		}
		return mapped, nil
	}
}

func dialogueToolCall(rec convdomain.ToolCallRecord) voiceports.DialogueToolCall {
	return voiceports.DialogueToolCall{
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

func dialogueActivityEntries(entries []convdomain.ActivityEntry) []voiceports.DialogueActivityEntry {
	if len(entries) == 0 {
		return nil
	}
	out := make([]voiceports.DialogueActivityEntry, 0, len(entries))
	for _, entry := range entries {
		dto := voiceports.DialogueActivityEntry{
			ID:        entry.ID,
			Kind:      string(entry.Kind),
			Round:     entry.Round,
			Placement: string(entry.Placement),
		}
		if entry.Range != nil {
			dto.Range = &voiceports.DialogueActivityRange{
				Source: string(entry.Range.Source),
				Start:  entry.Range.Start,
				End:    entry.Range.End,
			}
		}
		dto.Timing = dialogueActivityTiming(entry.Timing)
		if entry.Metadata != nil {
			dto.Metadata = &voiceports.DialogueActivityMetadata{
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

func dialogueActivityRounds(rounds []convdomain.ActivityRound) []voiceports.DialogueActivityRound {
	if len(rounds) == 0 {
		return nil
	}
	out := make([]voiceports.DialogueActivityRound, 0, len(rounds))
	for _, round := range rounds {
		out = append(out, voiceports.DialogueActivityRound{
			Number:   round.Number,
			Boundary: string(round.Boundary),
			Timing:   dialogueActivityTiming(round.Timing),
		})
	}
	return out
}

func dialogueActivityTiming(timing convdomain.ActivityTiming) *voiceports.DialogueActivityTiming {
	if timing.Start == nil && timing.End == nil && timing.Duration == nil {
		return nil
	}
	dto := &voiceports.DialogueActivityTiming{
		StartedAt: cloneTime(timing.Start),
		EndedAt:   cloneTime(timing.End),
	}
	if timing.Duration != nil {
		ms := timing.Duration.Milliseconds()
		dto.DurationMs = &ms
	}
	return dto
}

func cloneTime(value *time.Time) *time.Time {
	if value == nil {
		return nil
	}
	copy := *value
	return &copy
}

func dialogueSpeech(speech *conversationapp.SpeechEvent) *voiceports.DialogueSpeech {
	if speech == nil {
		return nil
	}
	return &voiceports.DialogueSpeech{
		Signal:            string(speech.Signal),
		Round:             speech.Round,
		FirstRoundHadText: speech.FirstRoundHadText,
		FinalText:         speech.FinalText,
		AlreadyStreamed:   speech.AlreadyStreamed,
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
	case conversationapp.ReplyReasoning:
		return voiceports.DialogueReasoning
	case conversationapp.ReplyToolCall:
		return voiceports.DialogueToolCallEvent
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
