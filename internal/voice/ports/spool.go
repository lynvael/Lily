package ports

import "context"

// EventRecord is one serialized voice presentation event stored in the spool.
// Payload is a JSON envelope {"v":1,"kind","data"} covering the voice events
// voice.state, voice.transcript and voice.interruption; reply.* events,
// live reasoning/tool/activity payloads and microphone levels bypass the spool.
// Priority records are protected from eviction while non-priority records
// remain.
type EventRecord struct {
	Priority bool
	Payload  []byte
}

// EventSpool is a thread-safe persistent FIFO of serialized voice events.
// Implementations may be shared between goroutines; Push appends at the tail
// and Pop removes the oldest record.
type EventSpool interface {
	Push(ctx context.Context, record EventRecord) error
	// Pop removes and returns the oldest record; ok is false when empty.
	Pop(ctx context.Context) (record EventRecord, ok bool, err error)
	Len(ctx context.Context) (int, error)
	// EvictOldestNonPriority removes the oldest non-priority record and
	// reports whether a record was removed.
	EvictOldestNonPriority(ctx context.Context) (bool, error)
	Clear(ctx context.Context) error
}
