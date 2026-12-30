package app

import (
	"bytes"
	"encoding/json"
	"fmt"
)

const (
	eventEnvelopeVersion = 1

	eventKindVoiceState        = "voice.state"
	eventKindVoiceTranscript   = "voice.transcript"
	eventKindVoiceInterruption = "voice.interruption"
)

type voiceEventEnvelope struct {
	Version int             `json:"v"`
	Kind    string          `json:"kind"`
	Data    json.RawMessage `json:"data"`
}

// isPriorityEvent marks events that must not be dropped on queue overflow.
func isPriorityEvent(event any) bool {
	switch event.(type) {
	case VoiceStateEvent:
		return true
	default:
		return false
	}
}

func encodeVoiceEvent(event any) ([]byte, error) {
	kind, err := voiceEventKind(event)
	if err != nil {
		return nil, err
	}
	data, err := json.Marshal(event)
	if err != nil {
		return nil, fmt.Errorf("voice: encode %s event: %w", kind, err)
	}
	payload, err := json.Marshal(voiceEventEnvelope{
		Version: eventEnvelopeVersion,
		Kind:    kind,
		Data:    data,
	})
	if err != nil {
		return nil, fmt.Errorf("voice: encode %s envelope: %w", kind, err)
	}
	return payload, nil
}

func voiceEventKind(event any) (string, error) {
	switch event.(type) {
	case VoiceStateEvent:
		return eventKindVoiceState, nil
	case VoiceTranscriptEvent:
		return eventKindVoiceTranscript, nil
	case VoiceInterruptionEvent:
		return eventKindVoiceInterruption, nil
	default:
		return "", fmt.Errorf("voice: encode event: unsupported type %T", event)
	}
}

func decodeVoiceEvent(payload []byte) (any, error) {
	var envelope voiceEventEnvelope
	if err := json.Unmarshal(payload, &envelope); err != nil {
		return nil, fmt.Errorf("voice: decode event: %w", err)
	}
	if envelope.Version != eventEnvelopeVersion {
		return nil, fmt.Errorf("voice: decode event: unsupported version %d", envelope.Version)
	}
	trimmed := bytes.TrimSpace(envelope.Data)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return nil, fmt.Errorf("voice: decode event %q: missing data", envelope.Kind)
	}
	switch envelope.Kind {
	case eventKindVoiceState:
		return decodeEventData[VoiceStateEvent](envelope)
	case eventKindVoiceTranscript:
		return decodeEventData[VoiceTranscriptEvent](envelope)
	case eventKindVoiceInterruption:
		return decodeEventData[VoiceInterruptionEvent](envelope)
	default:
		return nil, fmt.Errorf("voice: decode event: unknown kind %q", envelope.Kind)
	}
}

func decodeEventData[T any](envelope voiceEventEnvelope) (any, error) {
	var event T
	if err := json.Unmarshal(envelope.Data, &event); err != nil {
		return nil, fmt.Errorf("voice: decode %s event: %w", envelope.Kind, err)
	}
	return event, nil
}
