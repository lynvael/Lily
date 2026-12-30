package bootstrap

import (
	"context"
	"time"

	conversationapp "github.com/lynvael/Lily/internal/conversation/app"
	convdomain "github.com/lynvael/Lily/internal/conversation/domain"
	voiceports "github.com/lynvael/Lily/internal/voice/ports"
)

// dialogueAdapter adapts voice/ports.Dialogue to the shared turn coordinator.
type dialogueAdapter struct {
	coordinator *turnCoordinator
}

var _ voiceports.Dialogue = (*dialogueAdapter)(nil)

func newDialogueAdapter(coordinator *turnCoordinator) *dialogueAdapter {
	return &dialogueAdapter{coordinator: coordinator}
}

func (a *dialogueAdapter) SendMessages(
	ctx context.Context,
	texts []string,
	directive string,
) (string, error) {
	return a.coordinator.SendVoice(ctx, texts, directive)
}

func (a *dialogueAdapter) CancelReply(ctx context.Context, replyID string) error {
	id, err := convdomain.ParseMessageID(replyID)
	if err != nil {
		return err
	}
	return a.coordinator.CancelReply(ctx, id)
}

func mapDialogueEvent(ev conversationapp.ReplyEvent) voiceports.DialogueEvent {
	return mapDialogueEventWithOrigin(ev, false, 0)
}

func mapDialogueEventWithOrigin(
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
