package ui

import (
	"context"
	"errors"
	"fmt"

	voiceapp "github.com/lynvael/Lily/internal/voice/app"
	voiceports "github.com/lynvael/Lily/internal/voice/ports"
)

// VoiceBackend is the voice app API consumed by VoiceService.
type VoiceBackend interface {
	SetMicIntent(ctx context.Context, sequence int64, conversationID string) (bool, error)
	GetVoiceStatus() voiceapp.VoiceStatus
	SetVolume(volume float64)
	ListAudioDevices(ctx context.Context) (voiceports.AudioDevices, error)
	StartMicMonitor(ctx context.Context, deviceID string) error
	StopMicMonitor(ctx context.Context) error
	StopPlayback(ctx context.Context, messageID string) error
}

// VoiceService binds voice controls to the frontend.
type VoiceService struct {
	voice VoiceBackend
}

func NewVoiceService(voice VoiceBackend) *VoiceService {
	return &VoiceService{voice: voice}
}

// SetMicIntent applies a sequenced microphone intent; an empty conversationID
// turns the microphone off. It returns true only when the voice command loop
// applied this intent, false for stale or superseded intents, and an error for
// validation or capture failures.
func (s *VoiceService) SetMicIntent(sequence int64, conversationID string) (bool, error) {
	applied, err := s.voice.SetMicIntent(context.Background(), sequence, conversationID)
	if err != nil {
		return false, fmt.Errorf("ui: set mic intent: %w", err)
	}
	return applied, nil
}

// GetVoiceStatus returns the current voice state, availability, mic flag and
// live playback volume.
func (s *VoiceService) GetVoiceStatus() VoiceStatus {
	status := s.voice.GetVoiceStatus()
	return VoiceStatus{
		State:             string(status.State),
		Available:         status.Available,
		MicEnabled:        status.MicEnabled,
		Volume:            status.Volume,
		ConversationID:    status.ConversationID,
		PlaybackMessageID: status.PlaybackMessageID,
	}
}

// SetVolume applies the live playback volume in [0,1].
func (s *VoiceService) SetVolume(volume float64) {
	s.voice.SetVolume(volume)
}

// GetAudioDevices lists the available input and output devices for the audio
// device pickers. When voice is unavailable it reports Available=false with
// empty lists and no error; a listing failure returns an error so the UI can
// offer a retry.
func (s *VoiceService) GetAudioDevices() (AudioDevices, error) {
	empty := AudioDevices{Inputs: []AudioDevice{}, Outputs: []AudioDevice{}}
	if !s.voice.GetVoiceStatus().Available {
		return empty, nil
	}
	devices, err := s.voice.ListAudioDevices(context.Background())
	if err != nil {
		return empty, fmt.Errorf("ui: list audio devices: %w", err)
	}
	out := AudioDevices{
		Available: true,
		Inputs:    make([]AudioDevice, 0, len(devices.Inputs)),
		Outputs:   make([]AudioDevice, 0, len(devices.Outputs)),
	}
	for _, device := range devices.Inputs {
		out.Inputs = append(out.Inputs, AudioDevice{
			ID:        device.ID,
			Name:      device.Name,
			IsDefault: device.IsDefault,
		})
	}
	for _, device := range devices.Outputs {
		out.Outputs = append(out.Outputs, AudioDevice{
			ID:        device.ID,
			Name:      device.Name,
			IsDefault: device.IsDefault,
		})
	}
	return out, nil
}

// StartMicMonitor starts the microphone level monitor on deviceID (empty =
// system default).
func (s *VoiceService) StartMicMonitor(deviceID string) error {
	if err := s.voice.StartMicMonitor(context.Background(), deviceID); err != nil {
		if errors.Is(err, voiceapp.ErrMonitorSuperseded) {
			return nil
		}
		return fmt.Errorf("ui: start mic monitor: %w", err)
	}
	return nil
}

// StopMicMonitor stops the microphone level monitor.
func (s *VoiceService) StopMicMonitor() error {
	if err := s.voice.StopMicMonitor(context.Background()); err != nil {
		return fmt.Errorf("ui: stop mic monitor: %w", err)
	}
	return nil
}

// StopPlayback silences playback of the given assistant message without
// cancelling its generation.
func (s *VoiceService) StopPlayback(messageID string) error {
	if err := s.voice.StopPlayback(context.Background(), messageID); err != nil {
		return fmt.Errorf("ui: stop playback: %w", err)
	}
	return nil
}

// VoiceEventSink translates voice app events into Wails UI events.
type VoiceEventSink struct {
	emitter EventEmitter
}

var (
	_ voiceapp.EventSink     = (*VoiceEventSink)(nil)
	_ voiceapp.MicLevelSink  = (*VoiceEventSink)(nil)
	_ voiceapp.LiveReplySink = (*VoiceEventSink)(nil)
)

func NewVoiceEventSink(emitter EventEmitter) *VoiceEventSink {
	return &VoiceEventSink{emitter: emitter}
}

func (s *VoiceEventSink) VoiceState(event voiceapp.VoiceStateEvent) {
	if s.emitter == nil {
		return
	}
	s.emitter.Emit(EventVoiceState, VoiceStatePayload{
		State:             string(event.State),
		SessionID:         event.SessionID,
		ConversationID:    event.ConversationID,
		MicEnabled:        event.MicEnabled,
		PlaybackMessageID: event.PlaybackMessageID,
		Error:             event.Error,
	})
}

func (s *VoiceEventSink) VoiceTranscript(event voiceapp.VoiceTranscriptEvent) {
	if s.emitter == nil {
		return
	}
	s.emitter.Emit(EventVoiceTranscript, VoiceTranscriptPayload{
		ConversationID: event.ConversationID,
		Text:           event.Text,
	})
}

func (s *VoiceEventSink) VoiceConversationCreated(event voiceapp.VoiceConversationCreatedEvent) {
	if s.emitter == nil {
		return
	}
	s.emitter.Emit(EventConversationCreated, ConversationCreatedPayload{
		ConversationID:       event.ConversationID,
		Title:                event.Title,
		MessageID:            event.MessageID,
		UserMessageIDs:       event.UserMessageIDs,
		OriginConversationID: event.OriginConversationID,
		OriginDeleted:        event.OriginDeleted,
	})
}

func (s *VoiceEventSink) VoiceInterruption(event voiceapp.VoiceInterruptionEvent) {
	if s.emitter == nil {
		return
	}
	s.emitter.Emit(EventVoiceInterruption, VoiceInterruptionPayload{
		SessionID:      event.SessionID,
		ConversationID: event.ConversationID,
		Decision:       string(event.Decision),
		Transcript:     event.Transcript,
	})
}

func (s *VoiceEventSink) VoiceReplyDelta(event voiceapp.VoiceReplyDeltaEvent) {
	if s.emitter == nil {
		return
	}
	s.emitter.Emit(EventReplyDelta, ReplyDeltaPayload{
		ConversationID: event.ConversationID,
		MessageID:      event.MessageID,
		Delta:          event.Delta,
	})
}

func (s *VoiceEventSink) VoiceReplyReasoning(event voiceapp.VoiceReplyReasoningEvent) {
	if s.emitter == nil {
		return
	}
	s.emitter.Emit(EventReplyReasoning, ReplyReasoningPayload{
		ConversationID: event.ConversationID,
		MessageID:      event.MessageID,
		Delta:          event.Delta,
	})
}

func (s *VoiceEventSink) VoiceReplyToolCall(event voiceapp.VoiceReplyToolCallEvent) {
	if s.emitter == nil {
		return
	}
	s.emitter.Emit(EventReplyTool, ReplyToolCallPayload{
		ConversationID: event.ConversationID,
		MessageID:      event.MessageID,
		Call: MessageToolCall{
			ID:         event.Call.ID,
			Name:       event.Call.Name,
			Arguments:  event.Call.Arguments,
			Result:     event.Call.Result,
			Status:     event.Call.Status,
			IsError:    event.Call.IsError,
			DurationMs: event.Call.DurationMs,
			Truncated:  event.Call.Truncated,
		},
	})
}

func (s *VoiceEventSink) VoiceReplyActivity(event voiceapp.VoiceReplyActivityEvent) {
	if s.emitter == nil {
		return
	}
	payload := ReplyActivityPayload{
		ConversationID: event.ConversationID,
		MessageID:      event.MessageID,
		Entries:        make([]MessageActivityEntry, 0, len(event.Entries)),
		Rounds:         make([]MessageActivityRound, 0, len(event.Rounds)),
	}
	for _, entry := range event.Entries {
		dto := MessageActivityEntry{
			ID:        entry.ID,
			Kind:      entry.Kind,
			Round:     entry.Round,
			Placement: entry.Placement,
		}
		if entry.Range != nil {
			dto.Range = &MessageActivityRange{
				Source: entry.Range.Source,
				Start:  entry.Range.Start,
				End:    entry.Range.End,
			}
		}
		if entry.Timing != nil {
			dto.Timing = &MessageActivityTiming{
				StartedAt:  entry.Timing.StartedAt,
				EndedAt:    entry.Timing.EndedAt,
				DurationMs: entry.Timing.DurationMs,
			}
		}
		if entry.Metadata != nil {
			dto.Metadata = &MessageActivityMetadata{
				Kind:  entry.Metadata.Kind,
				Label: entry.Metadata.Label,
				Icon:  entry.Metadata.Icon,
				Group: entry.Metadata.Group,
			}
		}
		payload.Entries = append(payload.Entries, dto)
	}
	for _, round := range event.Rounds {
		dto := MessageActivityRound{
			Number:   round.Number,
			Boundary: round.Boundary,
		}
		if round.Timing != nil {
			dto.Timing = &MessageActivityTiming{
				StartedAt:  round.Timing.StartedAt,
				EndedAt:    round.Timing.EndedAt,
				DurationMs: round.Timing.DurationMs,
			}
		}
		payload.Rounds = append(payload.Rounds, dto)
	}
	s.emitter.Emit(EventReplyActivity, payload)
}

func (s *VoiceEventSink) VoiceReplyDone(event voiceapp.VoiceReplyDoneEvent) {
	if s.emitter == nil {
		return
	}
	s.emitter.Emit(EventReplyDone, ReplyDonePayload{
		ConversationID: event.ConversationID,
		MessageID:      event.MessageID,
		Text:           event.Text,
	})
}

func (s *VoiceEventSink) VoiceReplyFailed(event voiceapp.VoiceReplyFailedEvent) {
	if s.emitter == nil {
		return
	}
	s.emitter.Emit(EventReplyFailed, ReplyFailedPayload{
		ConversationID: event.ConversationID,
		MessageID:      event.MessageID,
		Error:          event.Error,
	})
}

func (s *VoiceEventSink) VoiceReplyCancelled(event voiceapp.VoiceReplyCancelledEvent) {
	if s.emitter == nil {
		return
	}
	s.emitter.Emit(EventReplyCancelled, ReplyCancelledPayload{
		ConversationID: event.ConversationID,
		MessageID:      event.MessageID,
	})
}

func (s *VoiceEventSink) VoiceMicLevel(event voiceapp.VoiceMicLevelEvent) {
	if s.emitter == nil {
		return
	}
	s.emitter.Emit(EventVoiceMicLevel, VoiceMicLevelPayload{
		Level: event.Level,
		Error: event.Error,
	})
}
