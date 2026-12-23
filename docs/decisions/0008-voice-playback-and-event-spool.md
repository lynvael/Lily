# ADR-0008: Negotiated Playback Format and Persistent Voice Event Spool

Status: Accepted (2026-12-23)
Date: 2026-12-23

## Context

Two voice-pipeline choices from the first MVP cut had to be fixed after the final audit:

1. **Playback format.** `malgo` opens the default device in shared mode; the device may negotiate a client format different from the requested one. In the first slice `voice/app` assumed the requested 48 kHz / 2 channels and `AudioOutput` could not report the device format, so clips were converted to a format the device might not use.
2. **Presentation event retention.** Events (`voice.state`, `voice.transcript`, `voice.conversation.created`, `voice.interruption`, `reply.delta/done/failed/cancelled`) are delivered asynchronously through a bounded in-memory queue of 256 events. On overflow the queue dropped the oldest `voice.state` first and otherwise the oldest event, so a long turn with a slow sink or a burst of deltas could lose terminal reply events and state transitions.

## Decision

**Negotiated playback.**

- `voice/ports.PlaybackRequest` is the desired format (48 kHz / 2 channels by default; `WithPlaybackFormat` overrides the request only). `voice/ports.PlaybackStream` exposes `Info() PlaybackInfo{SampleRate, Channels}` — the actual negotiated format. `Write` always accepts interleaved float32 samples in the format reported by `Info()`.
- `malgo` reads the device client format from `dev.SampleRate()` / `dev.PlaybackChannels()` (falling back to the requested values when the device reports zero), validates it, sizes the playback queue by the actual format and reports it from `Info()`.
- After `OpenPlayback`, `voice/app` reads `Info()`, validates the rate (`8000..384000` Hz) and channel count (`>= 1`) and converts every TTS `AudioClip` with `audio.ToPlayback` to the negotiated format before `PlaybackStream.Write`.

**Persistent event spool.**

- Memory holds the oldest FIFO prefix of up to **256** presentation events. The tail spills to SQLite through the `voice/ports.EventSpool` port (`EventRecord{Priority, Payload}`), capped at **768** records; the total is capped at **1024**.
- A new non-priority event when the total is at 1024 is dropped. Priority events — `VoiceStateEvent` and the terminal reply events `VoiceReplyDoneEvent`, `VoiceReplyFailedEvent`, `VoiceReplyCancelledEvent` — make room by evicting the oldest non-priority event: first in memory, then in the spool (`EvictOldestNonPriority`), otherwise the oldest event overall (`Pop`). FIFO order is preserved: refilled records move from the spool into the tail of memory (`topUpMemory`).
- The spool payload is a JSON envelope `{"v":1,"kind":"...","data":{...}}` covering the 8 event types (`voice.state`, `voice.transcript`, `conversation.created`, `voice.interruption`, `reply.delta`, `reply.done`, `reply.failed`, `reply.cancelled`); unknown versions/kinds/data are rejected on decode and the record is dropped with a warning.
- Spool operations run with a 2 s timeout; errors and drops are logged as warnings with throttling (first and every 100th). A `nil` spool keeps the memory-only fallback behavior (256 events, oldest `voice.state` dropped first, otherwise the oldest event).
- The SQLite adapter `adapters/persistence/sqlite/event_spool.go` implements the port over the shared DB via migration `00002_voice_event_spool.sql` (`voice_event_spool(seq, priority, payload)`). The spool is cleared once at application startup (`Clear` before the voice service is created; a failure is logged as a warning). Shutdown order is unchanged: voice `Stop` with the final event drain → conversation/app `Shutdown` → `db.Close`.
- `EventSink` now includes `VoiceConversationCreated` (`conversation.created`), matching the UI event.

## Alternatives considered

- **Keep the fixed MVP 48 kHz / 2 channels playback format** — rejected: on devices with a different client format clips would be written in the wrong format (wrong pitch/rate or a device error); `Info()` is a small contract addition and keeps the desired request configurable.
- **Memory-only event queue (256)** — rejected: long turns with a slow sink drop `reply.done`/state events, losing the UI terminal state.
- **Unbounded SQLite spool** — rejected: stale events accumulate across turns and restarts, with no clear retention or memory bound; the 1024 total bound keeps the spill bounded.
- **Drop the oldest event on every overflow** — rejected: a truncated stream can lose the terminal `voice.done`/`voice.state` while keeping old deltas; protecting priority events keeps the UI honest.
- **Replay the spool across restarts** — rejected: stale presentation events must not be replayed to a new UI session; the spool is cleared at startup.

## Consequences

- Simpler UX contract: playback adapts to the device format; terminal/state events survive bursts within the bound.
- More complex: `PlaybackStream` gains `Info()`; the malgo adapter publishes the negotiated format before starting the device and sizes its queue accordingly; `voice/app` validates `Info()` and converts each clip to the negotiated format; `voice/ports` gains `EventSpool`/`EventRecord`; the SQLite schema gains `voice_event_spool` (migration 2); bootstrap clears the spool at startup; event delivery warns/drops on persistent spool failure.
- Tests: negotiated playback (`TestPlaybackUsesNegotiatedInfo`, `TestPlaybackRejectsInvalidNegotiatedInfo`, `TestNegotiatedPlaybackInfo`, `TestPlaybackStreamInfo`), event codec and priority classification, memory/spill/overflow/eviction policies, spool errors, nil-spool fallback, final drain including spill, SQLite event spool (FIFO, eviction, clear, persistence across reopen, concurrency, schema constraints) — [testing.md](../standards/testing.md).

See [ports.md](../architecture/ports.md), [audio-pipeline.md](../architecture/audio-pipeline.md), [persistence.md](../architecture/persistence.md), [project-structure.md](../architecture/project-structure.md), [testing.md](../standards/testing.md), [ADR-0005](0005-cgo-audio-build.md), [ADR-0010](0010-decision-model-arbiter.md).
