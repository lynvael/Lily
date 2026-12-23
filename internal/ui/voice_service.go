package ui

import (
	"context"
	"fmt"

	voiceapp "github.com/lynvael/Lily/internal/voice/app"
)

// VoiceBackend is the voice app API consumed by VoiceService.
type VoiceBackend interface {
	EnableMic(ctx context.Context, conversationID string) error
	DisableMic(ctx context.Context) error
	GetVoiceStatus() voiceapp.VoiceStatus
	SetVolume(volume float64)
}

// VoiceService binds voice controls to the frontend.
type VoiceService struct {
	voice VoiceBackend
}

func NewVoiceService(voice VoiceBackend) *VoiceService {
	return &VoiceService{voice: voice}
}

// EnableMic starts microphone capture for the given conversation.
func (s *VoiceService) EnableMic(conversationID string) error {
	if err := s.voice.EnableMic(context.Background(), conversationID); err != nil {
		return fmt.Errorf("ui: enable mic: %w", err)
	}
	return nil
}

// DisableMic stops microphone capture without cancelling the current reply.
func (s *VoiceService) DisableMic() error {
	if err := s.voice.DisableMic(context.Background()); err != nil {
		return fmt.Errorf("ui: disable mic: %w", err)
	}
	return nil
}

// GetVoiceStatus returns the current voice state, availability, mic flag and
// live playback volume.
func (s *VoiceService) GetVoiceStatus() VoiceStatus {
	status := s.voice.GetVoiceStatus()
	return VoiceStatus{
		State:      string(status.State),
		Available:  status.Available,
		MicEnabled: status.MicEnabled,
		Volume:     status.Volume,
	}
}

// SetVolume applies the live playback volume in [0,1].
func (s *VoiceService) SetVolume(volume float64) {
	s.voice.SetVolume(volume)
}

// VoiceEventSink translates voice app events into Wails UI events.
type VoiceEventSink struct {
	emitter EventEmitter
}

var _ voiceapp.EventSink = (*VoiceEventSink)(nil)

func NewVoiceEventSink(emitter EventEmitter) *VoiceEventSink {
	return &VoiceEventSink{emitter: emitter}
}

func (s *VoiceEventSink) VoiceState(event voiceapp.VoiceStateEvent) {
	if s.emitter == nil {
		return
	}
	s.emitter.Emit(EventVoiceState, VoiceStatePayload{
		State:          string(event.State),
		SessionID:      event.SessionID,
		ConversationID: event.ConversationID,
		MicEnabled:     event.MicEnabled,
		Error:          event.Error,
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
		ConversationID: event.ConversationID,
		Title:          event.Title,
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
		Emotion:        event.Emotion,
		Style:          event.Style,
		Retort:         event.Retort,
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
