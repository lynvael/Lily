package app

import (
	"time"

	"github.com/lynvael/Lily/internal/voice/domain"
)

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

// VoiceReplyReasoningEvent is the live reasoning delta for voice turns; it is
// delivered on the separate live UI sink and never buffered or spooled.
type VoiceReplyReasoningEvent struct {
	ConversationID string `json:"conversationId"`
	MessageID      string `json:"messageId"`
	Delta          string `json:"delta"`
}

// VoiceMessageToolCall mirrors one recorded tool-call snapshot.
type VoiceMessageToolCall struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	Arguments  string `json:"arguments"`
	Result     string `json:"result,omitempty"`
	Status     string `json:"status"`
	IsError    bool   `json:"isError,omitempty"`
	DurationMs int64  `json:"durationMs"`
	Truncated  bool   `json:"truncated,omitempty"`
}

// VoiceReplyToolCallEvent is the live tool-call snapshot for voice turns; it
// is delivered on the separate live UI sink and never buffered or spooled.
type VoiceReplyToolCallEvent struct {
	ConversationID string               `json:"conversationId"`
	MessageID      string               `json:"messageId"`
	Call           VoiceMessageToolCall `json:"call"`
}

// VoiceActivityRange references canonical text/reasoning by UTF-8 bytes.
type VoiceActivityRange struct {
	Source string `json:"source"`
	Start  int    `json:"start"`
	End    int    `json:"end"`
}

// VoiceActivityTiming holds observed timing; absent fields are unknown.
type VoiceActivityTiming struct {
	StartedAt  *time.Time `json:"startedAt,omitempty"`
	EndedAt    *time.Time `json:"endedAt,omitempty"`
	DurationMs *int64     `json:"durationMs,omitempty"`
}

// VoiceActivityMetadata is trusted open-vocabulary tool metadata.
type VoiceActivityMetadata struct {
	Kind  string `json:"kind,omitempty"`
	Label string `json:"label,omitempty"`
	Icon  string `json:"icon,omitempty"`
	Group string `json:"group,omitempty"`
}

// VoiceActivityEntry is one changed activity entry (upsert by ID).
type VoiceActivityEntry struct {
	ID        string                 `json:"id"`
	Kind      string                 `json:"kind"`
	Round     int                    `json:"round"`
	Placement string                 `json:"placement"`
	Range     *VoiceActivityRange    `json:"range,omitempty"`
	Timing    *VoiceActivityTiming   `json:"timing,omitempty"`
	Metadata  *VoiceActivityMetadata `json:"metadata,omitempty"`
}

// VoiceActivityRound is one changed technical round (upsert by Number).
type VoiceActivityRound struct {
	Number   int                  `json:"number"`
	Boundary string               `json:"boundary"`
	Timing   *VoiceActivityTiming `json:"timing,omitempty"`
}

// VoiceReplyActivityEvent carries changed activity entries/rounds for a voice
// turn; it is delivered on the separate live UI sink and never spooled.
type VoiceReplyActivityEvent struct {
	ConversationID string               `json:"conversationId"`
	MessageID      string               `json:"messageId"`
	Entries        []VoiceActivityEntry `json:"entries,omitempty"`
	Rounds         []VoiceActivityRound `json:"rounds,omitempty"`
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

// LiveReplySink receives payload-bearing live reply events (reasoning, tool
// snapshots, activity changes) out of band: they bypass the voice event buffer
// and spool so reasoning and tool arguments/results are never persisted in the
// voice event spool. Implementations must be safe for concurrent calls and must
// not call back into Service synchronously.
type LiveReplySink interface {
	VoiceReplyReasoning(event VoiceReplyReasoningEvent)
	VoiceReplyToolCall(event VoiceReplyToolCallEvent)
	VoiceReplyActivity(event VoiceReplyActivityEvent)
}

// MicLevelSink receives ephemeral microphone level samples out of band (at the
// monitor tick rate, never buffered or spooled). Implementations may be called
// concurrently from the monitor ticker and the command loop and must be safe
// for concurrent calls; they must not call back into Service synchronously.
type MicLevelSink interface {
	VoiceMicLevel(event VoiceMicLevelEvent)
}
