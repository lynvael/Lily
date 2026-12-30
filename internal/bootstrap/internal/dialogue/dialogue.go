// Package dialogue adapts the turn coordinator to the voice dialogue port and
// maps conversation reply events to voice dialogue events.
package dialogue

import (
	"context"
	"sync"
	"time"

	conversationapp "github.com/lynvael/Lily/internal/conversation/app"
	convdomain "github.com/lynvael/Lily/internal/conversation/domain"
	voiceports "github.com/lynvael/Lily/internal/voice/ports"
)

// Handler receives mapped voice dialogue events and settlement.
type Handler interface {
	HandleReplyEvent(ev voiceports.DialogueEvent)
	HandleReplySettled(replyID string, err error)
}

// SpeechRetirer retires residual speech for a previous reply.
type SpeechRetirer interface {
	RetireReplySpeech(ctx context.Context, replyID string)
}

// Subscriber adapts turn events to a voice handler and can be rebound while
// bootstrap wires the voice backend.
type Subscriber struct {
	mu      sync.RWMutex
	handler Handler
}

// NewSubscriber creates a voice event subscriber with no handler attached.
func NewSubscriber() *Subscriber {
	return &Subscriber{}
}

// SetHandler replaces or clears the voice handler.
func (s *Subscriber) SetHandler(handler Handler) {
	s.mu.Lock()
	s.handler = handler
	s.mu.Unlock()
}

func (s *Subscriber) currentHandler() Handler {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.handler
}

// HandleReplyEvent maps one turn event to the voice dialogue contract.
func (s *Subscriber) HandleReplyEvent(
	ev conversationapp.ReplyEvent,
	fromVoice bool,
	sequence uint64,
) {
	handler := s.currentHandler()
	if handler == nil {
		return
	}
	handler.HandleReplyEvent(MapEvent(ev, fromVoice, sequence))
}

// HandleReplySettled forwards stream settlement to the voice handler.
func (s *Subscriber) HandleReplySettled(replyID string, err error) {
	handler := s.currentHandler()
	if handler == nil {
		return
	}
	handler.HandleReplySettled(replyID, err)
}

// RetireReplySpeech retires residual speech when the handler supports it.
func (s *Subscriber) RetireReplySpeech(ctx context.Context, replyID string) {
	handler := s.currentHandler()
	if handler == nil {
		return
	}
	if retirer, ok := handler.(SpeechRetirer); ok {
		retirer.RetireReplySpeech(ctx, replyID)
	}
}

// Coordinator is the narrow turn-coordinator surface used by the adapter.
type Coordinator interface {
	SendVoice(ctx context.Context, texts []string, directive string) (string, error)
	AppendUserMessages(ctx context.Context, texts []string) ([]convdomain.MessageID, error)
	CancelReply(ctx context.Context, replyID convdomain.MessageID) error
}

type adapter struct {
	coordinator Coordinator
}

var _ voiceports.Dialogue = (*adapter)(nil)

// New adapts the turn coordinator to voice/ports.Dialogue.
func New(coordinator Coordinator) voiceports.Dialogue {
	return &adapter{coordinator: coordinator}
}

func (a *adapter) SendMessages(
	ctx context.Context,
	texts []string,
	directive string,
) (string, error) {
	return a.coordinator.SendVoice(ctx, texts, directive)
}

func (a *adapter) AppendUserMessages(
	ctx context.Context,
	texts []string,
) ([]string, error) {
	ids, err := a.coordinator.AppendUserMessages(ctx, texts)
	if err != nil {
		return nil, err
	}
	out := make([]string, len(ids))
	for i, id := range ids {
		out[i] = string(id)
	}
	return out, nil
}

func (a *adapter) CancelReply(ctx context.Context, replyID string) error {
	id, err := convdomain.ParseMessageID(replyID)
	if err != nil {
		return err
	}
	return a.coordinator.CancelReply(ctx, id)
}

// MapEvent converts a conversation reply event into a voice dialogue event.
func MapEvent(
	ev conversationapp.ReplyEvent,
	fromVoice bool,
	sequence uint64,
) voiceports.DialogueEvent {
	mapped := voiceports.DialogueEvent{
		Kind:            mapDialogueEventKind(ev.Kind),
		MessageID:       string(ev.MessageID),
		UserMessageIDs:  userMessageIDStrings(ev.UserMessageIDs),
		Delta:           ev.Delta,
		Reasoning:       ev.Reasoning,
		Text:            ev.Text,
		Err:             ev.Err,
		ActivityEntries: dialogueActivityEntries(ev.ActivityEntries),
		ActivityRounds:  dialogueActivityRounds(ev.ActivityRounds),
		Speech:          dialogueSpeech(ev.Speech),
		FromVoice:       fromVoice,
		AdmissionSeq:    sequence,
	}
	if ev.ToolCall != nil {
		call := dialogueToolCall(*ev.ToolCall)
		mapped.ToolCall = &call
	}
	return mapped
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

func userMessageIDStrings(ids []convdomain.MessageID) []string {
	if len(ids) == 0 {
		return nil
	}
	out := make([]string, len(ids))
	for i, id := range ids {
		out[i] = string(id)
	}
	return out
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
	default:
		return voiceports.DialogueEventKind(kind)
	}
}
