package app

import "github.com/lynvael/Lily/internal/voice/domain"

// VoiceStateEvent is the UI state snapshot (voice.state payload).
type VoiceStateEvent struct {
	State             domain.VoiceState `json:"state"`
	SessionID         string            `json:"sessionId"`
	ConversationID    string            `json:"conversationId"`
	MicEnabled        bool              `json:"micEnabled"`
	PlaybackMessageID string            `json:"playbackMessageId"`
	Error             string            `json:"error,omitempty"`
}

// VoiceTranscriptEvent carries recognized user speech sent to the chat.
type VoiceTranscriptEvent struct {
	ConversationID string `json:"conversationId"`
	Text           string `json:"text"`
}

// VoiceConversationCreatedEvent reports a committed exchange move from a
// voice turn tool call. The text-UI-only exchange snapshot ("messages") is not
// carried in the voice payload: voice follows the new owner and reads stored
// artifacts through the dialogue port.
type VoiceConversationCreatedEvent struct {
	ConversationID       string   `json:"conversationId"`
	Title                string   `json:"title"`
	MessageID            string   `json:"messageId,omitempty"`
	UserMessageIDs       []string `json:"userMessageIds,omitempty"`
	OriginConversationID string   `json:"originConversationId,omitempty"`
	OriginDeleted        bool     `json:"originDeleted,omitempty"`
}

// VoiceInterruptionEvent reports a barge-in decision.
type VoiceInterruptionEvent struct {
	SessionID      string                      `json:"sessionId"`
	ConversationID string                      `json:"conversationId"`
	Decision       domain.InterruptionDecision `json:"decision"`
	Transcript     string                      `json:"transcript"`
}

// VoiceReplyDeltaEvent mirrors a streamed assistant reply delta for voice turns.
type VoiceReplyDeltaEvent struct {
	ConversationID string `json:"conversationId"`
	MessageID      string `json:"messageId"`
	Delta          string `json:"delta"`
}

// VoiceReplyDoneEvent reports a completed assistant reply for voice turns.
type VoiceReplyDoneEvent struct {
	ConversationID string `json:"conversationId"`
	MessageID      string `json:"messageId"`
	Text           string `json:"text"`
}

// VoiceReplyFailedEvent reports a failed assistant reply for voice turns.
type VoiceReplyFailedEvent struct {
	ConversationID string `json:"conversationId"`
	MessageID      string `json:"messageId"`
	Error          string `json:"error"`
}

// VoiceReplyCancelledEvent reports a cancelled assistant reply for voice turns.
type VoiceReplyCancelledEvent struct {
	ConversationID string `json:"conversationId"`
	MessageID      string `json:"messageId"`
}

// VoiceMicLevelEvent is an ephemeral microphone level sample: normalized level
// in [0,1] and an optional error message. Level events never enter the event
// buffer, spool or replay queue.
type VoiceMicLevelEvent struct {
	Level float64 `json:"level"`
	Error string  `json:"error,omitempty"`
}

// EventSink receives presentation events for the UI. Implementations must not
// call back into Service synchronously.
type EventSink interface {
	VoiceState(event VoiceStateEvent)
	VoiceTranscript(event VoiceTranscriptEvent)
	VoiceConversationCreated(event VoiceConversationCreatedEvent)
	VoiceInterruption(event VoiceInterruptionEvent)
	VoiceReplyDelta(event VoiceReplyDeltaEvent)
	VoiceReplyDone(event VoiceReplyDoneEvent)
	VoiceReplyFailed(event VoiceReplyFailedEvent)
	VoiceReplyCancelled(event VoiceReplyCancelledEvent)
}

// MicLevelSink receives ephemeral microphone level samples out of band (at the
// monitor tick rate, never buffered or spooled). Implementations may be called
// concurrently from the monitor ticker and the command loop and must be safe
// for concurrent calls; they must not call back into Service synchronously.
type MicLevelSink interface {
	VoiceMicLevel(event VoiceMicLevelEvent)
}
