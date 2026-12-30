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
	SetMicIntent(ctx context.Context, sequence int64, enabled bool) (bool, error)
	GetVoiceStatus() voiceapp.VoiceStatus
	SetVolume(volume float64)
	ListAudioDevices(ctx context.Context) (voiceports.AudioDevices, error)
	StartMicMonitor(ctx context.Context, deviceID string) error
	StopMicMonitor(ctx context.Context) error
	StopPlayback(ctx context.Context, messageID string) error
	GetVoiceDraft() voiceapp.VoiceDraftEvent
	DismissVoiceDraft(ctx context.Context) error
}

// VoiceService binds voice controls to the frontend.
type VoiceService struct {
	voice VoiceBackend
}

func NewVoiceService(voice VoiceBackend) *VoiceService {
	return &VoiceService{voice: voice}
}

// SetMicIntent applies a sequenced microphone intent for the single dialogue;
// enabled=false turns the microphone off and there is no conversation target.
// It returns true only when the voice command loop applied this intent, false
// for stale or superseded intents, and an error for validation or capture
// failures.
func (s *VoiceService) SetMicIntent(sequence int64, enabled bool) (bool, error) {
	applied, err := s.voice.SetMicIntent(context.Background(), sequence, enabled)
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
		PlaybackMessageID: status.PlaybackMessageID,
		Draft:             toVoiceDraftDTO(status.Draft),
	}
}

func toVoiceDraftDTO(draft voiceapp.VoiceDraftEvent) VoiceDraft {
	status := string(draft.Status)
	if status == "" {
		status = "idle"
	}
	return VoiceDraft{
		Version:          draft.Version,
		Status:           status,
		Text:             draft.Text,
		CountdownMs:      draft.CountdownMs,
		AutoSend:         draft.AutoSend,
		Recoverable:      draft.Recoverable,
		PendingFragments: draft.PendingFragments,
		Error:            draft.Error,
	}
}

// GetVoiceDraft returns the current read-only continuous draft snapshot.
func (s *VoiceService) GetVoiceDraft() VoiceDraft {
	return toVoiceDraftDTO(s.voice.GetVoiceDraft())
}

// DismissVoiceDraft clears a recoverable draft after manual recovery.
func (s *VoiceService) DismissVoiceDraft() error {
	if err := s.voice.DismissVoiceDraft(context.Background()); err != nil {
		return fmt.Errorf("ui: dismiss voice draft: %w", err)
	}
	return nil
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
// cancelling its generation or changing the microphone state.
func (s *VoiceService) StopPlayback(messageID string) error {
	if err := s.voice.StopPlayback(context.Background(), messageID); err != nil {
		return fmt.Errorf("ui: stop playback: %w", err)
	}
	return nil
}

// VoiceEventSink translates voice app events into Wails UI events. Reply
// streaming events are emitted once by ReplyEventSink for text and voice turns.
type VoiceEventSink struct {
	emitter EventEmitter
}

var (
	_ voiceapp.EventSink    = (*VoiceEventSink)(nil)
	_ voiceapp.MicLevelSink = (*VoiceEventSink)(nil)
	_ voiceapp.DraftSink    = (*VoiceEventSink)(nil)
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
		Text: event.Text,
	})
}

func (s *VoiceEventSink) VoiceInterruption(event voiceapp.VoiceInterruptionEvent) {
	if s.emitter == nil {
		return
	}
	s.emitter.Emit(EventVoiceInterruption, VoiceInterruptionPayload{
		SessionID:  event.SessionID,
		Decision:   string(event.Decision),
		Transcript: event.Transcript,
	})
}

func (s *VoiceEventSink) VoiceDraft(event voiceapp.VoiceDraftEvent) {
	if s.emitter == nil {
		return
	}
	s.emitter.Emit(EventVoiceDraft, toVoiceDraftDTO(event))
}

func (s *VoiceEventSink) VoiceMicLevel(event voiceapp.VoiceMicLevelEvent) {
	if s.emitter == nil {
		return
	}
	s.emitter.Emit(EventVoiceMicLevel, VoiceMicLevelPayload{
		Level:     event.Level,
		InputDbfs: event.InputDbfs,
		Processed: event.Processed,
		Error:     event.Error,
	})
}
