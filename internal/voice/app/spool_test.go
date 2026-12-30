package app

import (
	"context"
	"log/slog"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/lynvael/Lily/internal/voice/ports"
)

func TestVoiceEventCodecRoundTripsVoiceEventsOnly(t *testing.T) {
	events := []any{
		VoiceStateEvent{State: "speaking", SessionID: "s", MicEnabled: true, PlaybackMessageID: "m"},
		VoiceTranscriptEvent{Text: "hello"},
		VoiceInterruptionEvent{SessionID: "s", Decision: "yield", Transcript: "hello"},
	}
	for _, event := range events {
		payload, err := encodeVoiceEvent(event)
		require.NoError(t, err)
		decoded, err := decodeVoiceEvent(payload)
		require.NoError(t, err)
		require.Equal(t, event, decoded)
	}
	_, err := decodeVoiceEvent([]byte(`{"v":1,"kind":"conversation.created","data":{}}`))
	require.Error(t, err)
	_, err = decodeVoiceEvent([]byte(`{"v":2,"kind":"voice.state","data":{}}`))
	require.Error(t, err)
	require.True(t, isPriorityEvent(VoiceStateEvent{}))
	require.False(t, isPriorityEvent(VoiceTranscriptEvent{}))
	require.False(t, isPriorityEvent(VoiceInterruptionEvent{}))
}

type memorySpool struct {
	records []ports.EventRecord
}

func (s *memorySpool) Push(_ context.Context, record ports.EventRecord) error {
	s.records = append(s.records, record)
	return nil
}
func (s *memorySpool) Pop(context.Context) (ports.EventRecord, bool, error) {
	if len(s.records) == 0 {
		return ports.EventRecord{}, false, nil
	}
	r := s.records[0]
	s.records = s.records[1:]
	return r, true, nil
}
func (s *memorySpool) Len(context.Context) (int, error) { return len(s.records), nil }
func (s *memorySpool) EvictOldestNonPriority(context.Context) (bool, error) {
	for i, r := range s.records {
		if !r.Priority {
			s.records = append(s.records[:i], s.records[i+1:]...)
			return true, nil
		}
	}
	return false, nil
}
func (s *memorySpool) Clear(context.Context) error { s.records = nil; return nil }

type collectingSink struct {
	events []any
}

func (s *collectingSink) VoiceState(e VoiceStateEvent)           { s.events = append(s.events, e) }
func (s *collectingSink) VoiceTranscript(e VoiceTranscriptEvent) { s.events = append(s.events, e) }
func (s *collectingSink) VoiceInterruption(e VoiceInterruptionEvent) {
	s.events = append(s.events, e)
}

func TestEventBufferSpillAndPriorityEviction(t *testing.T) {
	spool := &memorySpool{}
	sink := &collectingSink{}
	buf := newEventBuffer(spool, slog.New(slog.DiscardHandler), sink)
	total := maxEventQueueTotal + 10
	for i := 0; i < total; i++ {
		buf.enqueue(VoiceTranscriptEvent{Text: "x"})
	}
	buf.mu.Lock()
	require.Equal(t, maxEventQueueTotal, len(buf.queue)+buf.spillCount)
	buf.mu.Unlock()

	// A priority state event evicts an oldest non-priority record.
	buf.enqueue(VoiceStateEvent{State: "listening"})
	buf.mu.Lock()
	require.Equal(t, maxEventQueueTotal, len(buf.queue)+buf.spillCount)
	buf.mu.Unlock()
	buf.shutdown()
	buf.drain()
	require.Len(t, sink.events, maxEventQueueTotal)
	foundState := false
	for _, ev := range sink.events {
		if _, ok := ev.(VoiceStateEvent); ok {
			foundState = true
		}
	}
	require.True(t, foundState)
}
