# ADR-0026: Independent Voice Capabilities, Playback Suppression and Conversational Metering

Status: Accepted (2026-12-28); implemented (2026-12-28); UI placement of the Chat voice control
amended by product decision 63 (2026-12-28: inline composer control; Settings `bottomPanel`
unchanged); `bargeIn` default statement superseded by product decision 64 (2026-12-28: default on
for fresh and missing settings, explicit saved `false` honored)
Date: 2026-12-28
Deciders: owner

Relates to: [ADR-0008](0008-voice-playback-and-event-spool.md) (playback and event spool),
[ADR-0011](0011-streaming-tts.md) (streaming TTS), [ADR-0015](0015-audio-devices-and-mic-monitor.md)
(audio devices and microphone level monitor; final-zero rule amended here),
[ADR-0018](0018-tts-phrase-limit.md) (phrase limit), [ADR-0024](0024-one-lily-entity.md) (one Lily
entity), product decisions 48, 49, 50, 54 and 58. UI placement, copy and accessibility are owned by
[design/voice.md](../design/voice.md), [design/settings.md](../design/settings.md),
[design/ui-ux.md](../design/ui-ux.md) and [design/chat.md](../design/chat.md).

## Context

The P3 voice UX items added two independent persistent voice permissions (`Microphone` and
`Lily's voice`, both on by default), an immediate message-scoped stop for Lily's speech, a calm
input-level mini-meter in the composer voice panel and one compact voice panel owned by the main
window. The backend could not express or enforce those permissions, had no way to stop the speech
of the current assistant message without cancelling its generation or the microphone, and only
emitted microphone levels through the explicit monitor started by the Settings Audio tab.

Three gaps had to be closed without changing existing voice behavior:

- A UI-only disable switch would leave backend capture, TTS, usage and device access active; the
  settings write and the running voice session must agree even after a failed save or a process
  restart.
- A playback stop has to be tied to the specific assistant message being spoken. `speaking` state
  alone is not enough: it does not identify the message, survives conversation moves and is also
  true during barge-in capture/arbitration when playback is paused or being replaced.
- Level metering during a conversation has to follow the actual capture stream without opening a
  second microphone stream or running two tickers, while the Audio-tab test monitor keeps working
  outside capture. ADR-0015 required `StopMicMonitor` to emit a final zero level.

`bargeIn` stayed default `false` until the echo fix and the P6 hardware verification pass (item 55);
this decision adds no interruption preference. Superseded 2026-12-28 by product decision 64:
`bargeIn` now defaults on for fresh and legacy-missing settings, explicit saved `false` honored.

## Decision

### Independent voice capabilities

- **Settings.** `settings.json`, the `Settings` aggregate and `ui.SettingsService` gain two
  independent persistent booleans, `microphoneEnabled` and `lilyVoiceEnabled`, both defaulting to
  `true`. Legacy files missing either field load as `true`; explicit `false` is preserved. The file
  store DTO uses pointer booleans without `omitempty`, so both fields are always serialized on
  save. Domain getters `MicrophoneEnabled`/`LilyVoiceEnabled`, update methods
  `UpdateMicrophoneEnabled`/`UpdateLilyVoiceEnabled` (events `FieldMicrophoneEnabled`/
  `FieldLilyVoiceEnabled`), `settings/app` service methods and UI bindings with the same names
  exist; `GetSettings` exposes both DTO fields and `cleanupMissingReferences` preserves them.
- **Snapshot.** `settings/app.Service` publishes `preserveThinking`, `microphoneEnabled` and
  `lilyVoiceEnabled` together in its committed lock-free preference snapshot after load and every
  successful commit; `VoiceCapabilitiesSnapshot() (microphoneEnabled, lilyVoiceEnabled, ok bool)`
  reads it without the writer lock. `voice/ports.AudioPreferences` gains `MicrophoneEnabled(ctx)`
  and `LilyVoiceEnabled(ctx)`. The bootstrap adapter reads `VoiceCapabilitiesSnapshot` and returns
  an error wrapping `settings/app.ErrNotLoaded` before the first load. Every backend capability
  read fails closed: a read error treats the microphone as disabled and Lily's voice as disabled
  and logs a warning.
- **Reconcile.** Bootstrap wraps the settings backend passed to `ui.NewSettingsService`: after a
  successful `UpdateMicrophoneEnabled` or `UpdateLilyVoiceEnabled` commit (the settings writer lock
  is already released) it synchronously calls the voice backend's
  `ApplyVoicePreferences(ctx)`. An unavailable voice backend is a no-op. Reconcile errors are
  logged and never fail the settings write. `ApplyVoicePreferences` reads both capabilities;
  microphone off or unreadable fences pending intent validation/open and disables an active capture
  (stopping the monitor first so it does not reopen); Lily's voice off or unreadable suppresses
  the current turn's playback. Enabling a capability never starts capture or resurrects a muted
  turn.

### Backend permission enforcement

- **Microphone.** `voice/app` checks the microphone capability when claiming a mic intent
  (`SetMicIntent`), in `EnableMic`, when completing an async capture open and in `StartMicMonitor`.
  Disabled or unreadable returns the new sentinel `ErrMicrophoneDisabled` (wrapping the read error
  when read fails) and reconciles to disabled: pending validation/open is fenced, an active capture
  is closed, and the monitor is stopped before `disableMic` so a tap monitor is not reopened.
  Microphone-off intents (`SetMicIntent` empty ID, `DisableMic`) remain allowed and return success
  when applied. Re-enabling never starts capture; capture opens only on a new mic-on intent.
- **Lily's voice.** The turn records `speechSuppressed` when `LilyVoiceEnabled` is off or
  unreadable at reply start. A suppressed turn uses the same playback-detach primitive as
  `StopPlayback`, never builds a TTS provider, splitter phrases, playback stream or TTS usage, yet
  still emits reply deltas, `reply.done`, persists the assistant message and reports an empty
  reply from the actual reply text. Enabling Lily's voice while a silent turn is in flight does not
  voice it.

### Message-scoped playback stop and silent-turn lifecycle

- **API.** `voice/app.Service.StopPlayback(ctx, messageID)` is exposed as
  `ui.VoiceService.StopPlayback(messageID)` and frontend `stopPlayback(messageId)` (operation
  `voice.stopPlayback`). Empty, mismatched, stale (no current turn or a different message) and
  already-stopped IDs are no-ops without state events.
- **Playback identity.** `playbackMessageId` is published in `voice.state` and `VoiceStatus`
  after the playback worker is installed (so a status snapshot carries the id for reload and a
  pre-playback stop can still target the turn by its assistant message id), and cleared on every
  detach including interruption. The original assistant message id survives an exchange move.
  `VoiceStatus` also carries `conversationId` for reload. Stopping uses the same detach primitive
  for `StopPlayback`, Lily-voice suppression and barge-in cancellation: it cancels and closes the
  playback worker and stream, closes the deferred ack and clears deferred phrases. It never
  cancels LLM generation or the microphone and never emits `reply.cancelled`.
- **Turn latch and transitions.** A matching stop sets the turn's `speechSuppressed` latch. New
  domain transitions: `PlaybackStopped` (`speaking → thinking`, clears segment/interrupting) and
  `ReplyFinished` (`thinking → listening` if mic is on else `idle`).
  - Stop while `speaking`: `thinking`, later terminal reply + stream settlement →
    `ReplyFinished` → `listening`/`idle`.
  - Stop while `thinking` (before playback): stays `thinking`; once playback never starts, the
    terminal+settled reply finishes through `ReplyFinished`.
  - Stop during barge-in: capture and the pending decision are preserved; after the interruption
    path the suppressed turn silently normalizes back to `thinking` (or finishes) for continue,
    discard, no-speech and mic-disable cases, with no false `speaking` state. `yield`/`retort`
    keep their ordinary cancellation behaviour.
  - Barge-in still requires an actual playback run; a suppressed turn has none.
- **TTS usage.** Usage already recorded for played phrases is preserved. A synthesis request
  cancelled in flight by the stop is recorded as `cancelled`; suppressed phrases that never
  started synthesis record no TTS usage at all.

### Single conversational level publisher

- **Ownership.** Confirmed microphone capture owns one level publisher/ticker over the pre-AEC
  capture level (`captureLevelBits`); `voice.micLevel` is emitted automatically during capture
  without `StartMicMonitor`. The Audio-tab monitor keeps its selected device and tap intent but
  creates no second ticker and opens no second stream while capture is active. Outside capture the
  explicit monitor may own its own stream and publisher. A previous publisher is stopped and joined
  before a new one starts; the sampled level resets between captures.
- **Final zero and sources.** The final `voice.micLevel {level: 0}` is emitted only when the last
  level source ends, determined by `hasLevelSource()`: capture publisher, pending monitor open, or
  an own-stream monitor publisher/stream. A bare tap marker is not a source. `StopMicMonitor`
  during active capture neither zeroes nor disturbs the capture feed.
- **Errors and cadence.** Capture read errors stay `voice.state`; monitor/own-stream read errors
  emit `voice.micLevel` with `error`. Levels remain ephemeral (never buffered, spooled or
  replayed), emitted at 100 ms by default with smoothing attack `0.6` / release `0.15` and the
  existing RMS/dBFS mapping. This **amends the ADR-0015 final-zero rule**: see the amendment note
  in [ADR-0015](0015-audio-devices-and-mic-monitor.md).

### UI placement boundary

The backend contract above is independent of presentation. One compact voice panel owned by `App`
is mounted through slots (`ChatScreen` `beforeComposer` after `MessageList` before `Composer`,
outside the scroll area; `SettingsScreen` `bottomPanel` above the save footer and also rendered in
the loading and `settings.load` error branches), the chat header has no voice elements, the
composer loses `MicButton`, and Settings → Voice gains the `Voice controls` card with immediate
flushes and stop-capture/stop-playback gestures. Copy, states, errors and accessibility rules live
in the design documents.

**Amendment (2026-12-28, product decision 63):** Chat placement changed after delivery: the Chat
branch of `VoicePanel` now renders inline in the composer control row (`Dictate`/`Stop` pill,
destructive dot + dashed `VoiceDashedLevelMeter`, inline status and `Stop playback`), with no
separate panel above the composer and no `beforeComposer` slot; Settings `bottomPanel` is unchanged.
No backend contract above changes.

## Alternatives considered

| Alternative | Verdict |
|---|---|
| A separate monitor service | Rejected (as in ADR-0015): two microphone owners would race; the capture pipeline itself is the only source that always matches the active device and needs no second stream |
| Browser `getUserMedia` or frontend level monitor | Rejected (as in ADR-0015): a separate permission/device path diverges from the backend capture and the WebView would compete with it |
| Capture ticker plus the existing monitor tap ticker | Rejected: duplicate `voice.micLevel` publishers at different phases overwrite each other's level and smoothing, and stopping one would zero the other's feed |
| Derive "is Lily speaking" from session state alone for stop playback | Rejected: `speaking` is also true during barge-in capture/arbitration, carries no message identity across moves or reloads, and cannot distinguish a stale click from the active message; an explicit `playbackMessageId` is required |
| Preference-only UI switches without backend enforcement | Rejected: a disabled microphone switch would still allow capture, TTS and usage through the mic intent, monitor and voice turns; a failed settings write plus UI-only stop gestures would leave capture or playback running with no backend fence |
| Add a separate interruption preference for item 55 | Rejected: the owner's default interruption behavior is the default barge-in on decision; no new preference exists, and `bargeIn` stayed default `false` until P6 (superseded 2026-12-28 by product decision 64: default on) |

## Consequences

- Two capabilities are enforced at the backend boundary and reconciled after successful settings
  writes; a failed save leaves the UI/visible state and footer Retry honest while the immediate
  off gestures still protect privacy (capture/playback stop even if persistence fails).
- Fail-closed reads mean a transient settings/preferences read error suppresses voice input or
  speech rather than leaking audio; errors are logged for diagnosis.
- `StopPlayback` stops only speech: generation, streaming deltas, persistence and the microphone
  continue, and a suppressed turn ends through `ReplyFinished` instead of `reply.cancelled`.
- Barge-in normalization avoids a false `speaking` state after a stop during barge-in, while
  `yield`/`retort` semantics are unchanged; the existing P6 gate was unchanged at the time and is
  superseded for the `bargeIn` default by product decision 64 (P3/P6 remain pending before
  hardware acceptance).
- The capture pipeline owns level publishing; `StopMicMonitor` no longer always emits a final zero
  (amending ADR-0015).
- Risks: level publisher ownership must respect stop/join ordering around capture switches;
  stale stop calls are ignored by message id; a monitor open pending while capture stops holds the
  feed alive until it settles (covered by tests).
- Tests (implemented): `internal/voice/app/capabilities_test.go` (permission enforcement, fences,
  pending-open revocation, reconcile both preferences, silent turn/empty reply/no resurrection,
  stop playback during speaking/thinking/barge-in/move/streaming synthesis/no-op cases, TTS usage,
  automatic capture levels, stop monitor during capture), `internal/voice/app/monitor_test.go`
  (publisher handover, final zero only without sources, permission-disabled disable, pending
  monitor handover), `internal/voice/domain/voice_session_test.go` (`PlaybackStopped`,
  `ReplyFinished`), `internal/settings/domain/settings_test.go`,
  `internal/settings/app/service_test.go` (capabilities snapshot/update/cleanup preservation),
  `adapters/settings/file/store_test.go` (pointer fields, legacy defaults),
  `internal/ui/services_test.go`, `internal/ui/voice_service_test.go` (status/event fields,
  `StopPlayback`), `internal/bootstrap/voice_test.go` (snapshot adapter, explicit false,
  not loaded), `internal/bootstrap/app_voice_reconcile_test.go` (reconcile after successful write,
  skipped on write error, swallowed/logged reconcile error, unavailable backend no-op);
  `frontend/tests/voiceLifecycle.test.ts`, `frontend/tests/voicePanelMode.test.ts`,
  `frontend/tests/settingsSave.test.ts`, `frontend/tests/settingsDraft.test.ts`,
  `frontend/tests/uiFailure.test.ts`.
- Not changed at the time: `bargeIn` default stayed `false` until the echo fix and P6 hardware
  verification (item 55); superseded 2026-12-28 by product decision 64 (default on for fresh and
  missing settings, explicit saved `false` honored; P3/P6 remain pending before hardware
  acceptance). Message queue (items 42/59), message Retry/Edit (item 43), Russian localization
  (item 47) and the small-model setting (items 51/62) remain pending.

See [voice-contracts.md](../architecture/voice-contracts.md),
[audio-pipeline.md](../architecture/audio-pipeline.md),
[settings-contracts.md](../architecture/settings-contracts.md),
[barge-in.md](../architecture/barge-in.md), [design/voice.md](../design/voice.md),
[design/settings.md](../design/settings.md), [design/ui-ux.md](../design/ui-ux.md),
[design/chat.md](../design/chat.md), [frontend.md](../standards/frontend.md),
[frontend-state.md](../standards/frontend-state.md),
[product-decisions.md](../product-decisions.md), [ADR-0015](0015-audio-devices-and-mic-monitor.md).
