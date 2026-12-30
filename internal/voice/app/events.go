package app

import (
	"time"

	"github.com/lynvael/Lily/internal/voice/domain"
)

// VoiceStateEvent is the UI state snapshot (voice.state payload).
type VoiceStateEvent struct {
	State             domain.VoiceState `json:"state"`
	SessionID         string            `json:"sessionId"`
	MicEnabled        bool              `json:"micEnabled"`
	PlaybackMessageID string            `json:"playbackMessageId"`
	Error             string            `json:"error,omitempty"`
}

// VoiceTranscriptEvent carries recognized user speech sent to the chat.
type VoiceTranscriptEvent struct {
	Text string `json:"text"`
}

// VoiceInterruptionEvent reports a barge-in decision.
type VoiceInterruptionEvent struct {
	SessionID  string                      `json:"sessionId"`
	Decision   domain.InterruptionDecision `json:"decision"`
	Transcript string                      `json:"transcript"`
}

// VoiceMicLevelEvent is an ephemeral microphone level sample: normalized
// pre-cancellation level in [0,1], the highest final-input frame RMS in dBFS
// since the previous tick (absent when no frame arrived), whether that input
// passed through AEC, and an optional error message. Level events never enter
// the event buffer, spool or replay queue.
type VoiceMicLevelEvent struct {
	Level     float64  `json:"level"`
	InputDbfs *float64 `json:"inputDbfs,omitempty"`
	Processed bool     `json:"processed"`
	Error     string   `json:"error,omitempty"`
}

// VoiceDraftEvent is the ephemeral versioned continuous draft status. It
// carries read-only preview text and countdown; it is never spooled, logged or
// persisted.
type VoiceDraftEvent struct {
	Version          uint64             `json:"version"`
	Status           domain.DraftStatus `json:"status"`
	Text             string             `json:"text"`
	CountdownMs      int64              `json:"countdownMs"`
	AutoSend         bool               `json:"autoSend"`
	Recoverable      bool               `json:"recoverable"`
	PendingFragments int                `json:"pendingFragments"`
	Error            string             `json:"error,omitempty"`
}

// DraftSink receives ephemeral continuous draft updates out of band (never
// buffered or spooled). Implementations may be called from the command loop
// and must not call back into Service synchronously.
type DraftSink interface {
	VoiceDraft(event VoiceDraftEvent)
}

// EventSink receives voice presentation events for the UI. Reply streaming
// events are delivered once by the shared reply reader, not by voice.
// Implementations must not call back into Service synchronously.
type EventSink interface {
	VoiceState(event VoiceStateEvent)
	VoiceTranscript(event VoiceTranscriptEvent)
	VoiceInterruption(event VoiceInterruptionEvent)
}

// MicLevelSink receives ephemeral microphone level samples out of band (at the
// monitor tick rate, never buffered or spooled). Implementations may be called
// concurrently from the monitor ticker and the command loop and must be safe
// for concurrent calls; they must not call back into Service synchronously.
type MicLevelSink interface {
	VoiceMicLevel(event VoiceMicLevelEvent)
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
