package app

import "github.com/lynvael/Lily/internal/voice/domain"

// VoiceStateEvent is the UI state snapshot (voice.state payload).
type VoiceStateEvent struct {
	State          domain.VoiceState `json:"state"`
	SessionID      string            `json:"sessionId"`
	ConversationID string            `json:"conversationId"`
	MicEnabled     bool              `json:"micEnabled"`
	Error          string            `json:"error,omitempty"`
}

// VoiceTranscriptEvent carries recognized user speech sent to the chat.
type VoiceTranscriptEvent struct {
	ConversationID string `json:"conversationId"`
	Text           string `json:"text"`
}

// VoiceConversationCreatedEvent reports a conversation created by a voice turn tool call.
type VoiceConversationCreatedEvent struct {
	ConversationID string `json:"conversationId"`
	Title          string `json:"title"`
}

// VoiceInterruptionEvent reports a barge-in decision.
type VoiceInterruptionEvent struct {
	SessionID      string                      `json:"sessionId"`
	ConversationID string                      `json:"conversationId"`
	Decision       domain.InterruptionDecision `json:"decision"`
	Transcript     string                      `json:"transcript"`
	Emotion        string                      `json:"emotion,omitempty"`
	Style          string                      `json:"style,omitempty"`
	Retort         string                      `json:"retort,omitempty"`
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
