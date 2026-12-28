# Voice Experience

Status: Current
Scope: microphone, playback and interruption experience — mic enable/disable semantics, the main
window's composer voice panel, voice capabilities in Settings, barge-in feedback, stop playback,
the input-level mini-meter, echo/noise suppression controls as the user meets them, TTS phrase
limit experience and pending hardware gates. Control-level detail is in
[settings.md](settings.md); shared UX in [ui-ux.md](ui-ux.md); backend contracts in
[voice-contracts.md](../architecture/voice-contracts.md) and
[audio-pipeline.md](../architecture/audio-pipeline.md).

## Voice panel

The compact voice panel is owned by the main window (`App`), not by `ChatScreen` or
`SettingsScreen`. `App` mounts one `VoicePanel` instance through slots:

- **Chat**: `ChatScreen` `beforeComposer` slot, directly above the composer, outside the message
  scroll area. Top-to-bottom order in the chat column: header / `ErrorBanner` / `MessageList` /
  voice panel / `Composer`. The chat header carries no voice elements; the composer has no
  microphone button.
- **Settings**: `SettingsScreen` `bottomPanel` slot, placed above the save footer and outside the
  scrolling content; it is also rendered in the settings loading branch and the `settings.load`
  error branch.

Layout:

- **Collapsed idle** (Chat only): a neutral 40×40 microphone button at the composer edge. When
  the global `Microphone` capability is off, the panel and its meter are hidden; both voice
  capabilities off and settled gives a plain text UI.
- **Expanded**: left — 40×40 mic toggle with its actual state (`Mic on`/`Mic off`) and the input
  level mini-meter; centre — a distinct icon with the cycle label (`Listening…`,
  `Capturing speech…`, `Transcribing…`, `Deciding how to respond…`, `Thinking…`, `Speaking…`)
  and, only when one happened, the secondary line `Barge-in: Lily stopped` / `Lily continued` /
  `Lily retorted` (transcript in the title); right — `Stop playback`, shown only while
  `playbackMessageId` is set.
- **Settings visibility**: the panel is visible only while a voice session is active,
  connecting, or needs attention (an error or interruption); it is hidden when the microphone is
  off and no session is active. Settings can stop an already active or connecting capture
  session; enabling capture for a conversation remains available only in Chat. Journal gets no
  voice controls.
- **Focus**: the panel never steals focus. If `Stop playback` disappears and focus was lost to
  `body`, focus moves to the mic button, the panel root, or the chat composer/settings content.
- **Layout adaptation**: narrow Chat expanded panels reflow to a compact stacked layout below
  560 px with wrapping (no truncation); Settings wraps safely. The mic button, state labels and
  error notices are not clipped.

Connecting and capture states:

- `Connecting microphone…` is a neutral cancellable state; the mic control activates a higher
  sequence Off while the open is still pending. `Cancelling microphone connection…` is neutral and
  disabled until the backend confirms. `Mic off` is not shown before disable is confirmed; the
  primary accent and `Mic on` appear only after capture is confirmed (`micEnabled`).
- While stopping an active capture, the panel keeps `Mic on` with `· Stopping…` and disables
  repeat clicks. `Mic on`/`Mic off` are independent of the turn cycle.
- In Settings the mic control is static `Mic off` when the mic is off while Lily is still
  thinking/speaking; Settings does not offer enabling a new capture.
- User disable is distinguished from technical unavailability: a permitted but unavailable voice
  backend shows a disabled factual mic control with its reason (`Voice is unavailable in this
  build`, or `Voice is unavailable` after a failed status request); with `Microphone` off the
  control and meter are removed entirely.

## Microphone control

- **Single activation point**: the panel's microphone on/off button (labels "Turn microphone
  on"/"Turn microphone off", `aria-pressed`; a connecting control is "Cancel microphone
  connection"); it calls `VoiceService.SetMicIntent(sequence, conversationID)` through
  `voiceStore`. The intent carries the open conversation id for on (it must exist: new
  conversations come from the model's `create_conversation` app tool — on a committed exchange
  move `conversation.created` selects the destination and moves the mic target with it — or the
  UI "Create conversation" action) and an empty id for off.
- The control treats `micDesired || micEnabled` as on, so Off stays reachable while capture is
  still opening; a pending disable keeps it disabled until ack or error.
- Disabled reasons shown as title/description: "Select or create a conversation first" when the
  mic is off and no conversation is active; "This conversation is being deleted" while locked;
  "Loading voice status…" before the status loads; "Voice is unavailable in this build" on an
  unavailable backend, "Voice is unavailable" after a failed status request. The control never
  puts raw backend error text in its title; errors appear in the panel's notices.
- When the global `Microphone` capability is off, mic intents fail closed in the backend
  (`ErrMicrophoneDisabled`); the panel has no mic control, and the Audio-tab monitor is disabled.
- VAD segmentation happens in Go. The UI stays on the chat screen: voice turns are ordinary
  messages in that conversation, `reply.*` events stream the answer, and `voice.transcript
  {conversationId, text}` reports the recognized text (shown as an optimistic user message,
  reconciled on the terminal event — see [chat.md](chat.md)).
- The mic control stays usable while a reply streams.

## Mic on/off semantics

- Mic off means only "do not transcribe speech to text and do not send it to chat". It closes capture and
  makes barge-in impossible, but it does **not** cancel Lily's current reply, playback or TTS and does
  **not** end the voice session; the answer keeps playing and the state moves to `idle` only after it
  finishes.
- Mic on makes capture/VAD active, including during `speaking` when barge-in is enabled.
- While the mic is on, switching the active conversation in the sidebar is guarded: `chatStore` waits
  for the `voiceStore.guardConversationTarget(id)` ack (target row spinner + sr-only "Switching…",
  `aria-busy`) before committing, then re-targets the session with a new intent. Clearing the active
  conversation sends Off (empty id); deleting the active conversation sends Off before clearing the
  thread; deleting a pending target cancels that selection and restores the guard for the active
  conversation.
- A `false` ack or error reconciles the logical `micDesired` state to the actual reported
  `micEnabled`/`conversationId` and surfaces the error in the panel.
- A superseded intent is not an error; a newer state event or capture failure wins over an older
  ack; an auto-disable clears desired even with an empty error unless a newer enable is pending.
- When a voice turn's `create_conversation` moves the exchange, the reply keeps playing in the new
  conversation, the mic/session target follows it, and the new conversation is selected in the
  sidebar; a newer explicit navigation is preserved, and an origin left empty disappears without
  turning the mic off.

## Voice states and interruption feedback

- The panel center shows `listening → capturing → transcribing → arbitrating → thinking →
  speaking`, fed only by `voice.state` events `{state, sessionId, conversationId, micEnabled,
  playbackMessageId, error?}` from Go; no UI timers or guesses.
- Labels: "Listening…", "Capturing speech…", "Transcribing…", "Deciding how to respond…",
  "Thinking…", "Speaking…". "Mic on"/"Mic off" are shown independently of the cycle.
- Interruption feedback: the secondary line `Barge-in: Lily stopped/continued/retorted` (with the
  transcript in the title) is shown only when an interruption happened and is cleared on idle,
  listening, a new capture, or a fresh idle/listening state; `arbitrating` shows "Deciding how to
  respond…" while the decision model runs. `voice.interruption {sessionId, conversationId,
  decision, transcript}` (legacy `emotion`/`style`/`retort` fields removed; a Go contract test
  pins the payload fields).

## Stop playback

- `Stop playback` appears only when `voice.state`/status reports a `playbackMessageId` (the
  assistant message whose speech is playing). It calls `VoiceService.StopPlayback(messageID)`
  through `voiceStore.stopPlayback`.
- It stops Lily's speech for that assistant message immediately without cancelling LLM generation,
  disabling the microphone or emitting `reply.cancelled`: the reply keeps streaming and persists,
  and the session moves to `Thinking…` until the reply finishes (then `Listening…`/`idle`). The
  header `Stop` remains the generation stop. A failed stop shows the dismiss-only
  `voice.stopPlayback` error below the panel.
- `Lily's voice` off in Settings uses the same speech-stop path: the current spoken reply is
  silenced and later replies are silent (voice input keeps working); generation and chat replies
  still complete. Enabling it again does not voice an already-silent reply.

## Barge-in and interruption

- **Switch**: Settings → Advanced → Interruptions "Voice barge-in (hands-free)" (`bargeIn`, default off
  until the manual hardware smoke gate passes) — [settings.md](settings.md#advanced-tab). Off is the
  half-duplex fallback: speech during Lily's reply is ignored. No new interruption preference exists;
  the Decision model and decision/retort prompts sit beside the switch, and with barge-in on and no
  Decision model selected Lily stops speaking and treats what you say as a new message. The owner
  decision (item 55) is default barge-in on; `bargeIn` stays default `false` until the
  echo-cancellation fix and the P6 hardware verification pass (see Limitations and pending gates).
- **When on**: you can speak while Lily is speaking, with speakers or headphones; Lily's own voice is
  removed from the microphone. Echo cancellation is always on with the microphone (no off switch); its
  mechanics, tuning and echo-processing limits belong to
  [barge-in.md](../architecture/barge-in.md) and
  [echo-cancellation.md](../architecture/echo-cancellation.md)
  ([ADR-0013 echo cancellation](../decisions/0013-echo-cancellation.md)). The noise suppression switch
  and slider are described in [settings.md](settings.md).
- **What you see**: a phrase spoken during playback either stops Lily and is answered, lets the current
  reply finish and is answered afterwards, or receives an in-character retort reply (yield / continue /
  retort). No arbiter profile is selected by default; without one speech during `speaking` yields
  immediately. A stopped/suppressed reply never returns to a false `Speaking…` state during
  barge-in. Decision rules, arbiter fallback and batching belong to
  [barge-in.md](../architecture/barge-in.md).

## Level meter and settings capabilities

- **Voice controls card** (Settings → Voice): two independent persistent switches, `Microphone`
  (hint "For voice input. When off, the microphone button and input level meter are removed.")
  and `Lily's voice` (hint "For speaking replies aloud. Voice input keeps working when off."),
  both enabled by default ([settings.md](settings.md#voice-tab)). Both off gives a plain text UI.
- **Panel mini-meter**: a calm, non-clickable input-level bar (`aria-hidden="true"`, no
  decorative animation, not announced by screen readers), shown only during confirmed capture
  with the `Microphone` capability on. It follows `voice.micLevel` (normalized 0..1, ~10 Hz) and
  is not replayed after reconnect. Backend capture publishes the level automatically without
  starting the Audio-tab monitor.
- **Subscription rule**: `voice.micLevel` is subscribed only by the small meter components
  (shared ref-counted `useVoiceMicLevelEvents` in the panel meter and the Audio-tab meter), not
  at `App` level or by the whole panel.
- **Audio tab gating**: committed `microphoneEnabled` off suppresses the Audio-tab monitor and
  disables the microphone input select and meter with the reason `Microphone is off in Settings
  → Voice.` (also the meter hint), while speaker/output selection and output volume stay usable.
  A permitted but unavailable backend keeps the technical unavailable copy.

## Devices, monitor and playback

- Settings → Audio holds the microphone/speaker selects, microphone level meter and output volume
  ([settings.md](settings.md#audio-tab)). Device IDs are opaque OS strings and may change when hardware
  is re-enumerated; a saved ID for an unplugged device stays selected as "Unavailable device — select
  another".
- Capture never falls back to another microphone; the failure is shown. Playback retries once with the
  system default device when the selected output is invalid/unavailable.
- The selected input applies from the next time the mic is turned on; the selected output from the next
  voice reply (a reply already playing is not interrupted). Output volume applies immediately.
- The Audio-tab microphone level test follows `voice.micLevel` (normalized 0..1, ~10 Hz) while the
  Audio tab is open and the microphone capability is on. During active capture the backend feeds
  the meter from that same capture stream (the monitor only records the selected device/tap
  intent; no second stream or ticker). Outside capture the monitor opens its own capture stream on
  the selected input for the duration of the tab, so an OS microphone-in-use indicator may appear;
  the meter is best-effort and not replayed after reconnect.
- Audio errors stay local to the Audio card: device-list failure `ErrorNotice` (`audio.devices`,
  `Retry` reloads devices only), monitor start / `voice.micLevel {level, error?}` failure
  `ErrorNotice` (`audio.monitor`, `Retry` only while audio is usable), live volume `SetVoiceVolume`
  failure `ErrorNotice` (`audio.volume`, `Retry` repeats the live call with the current value; stale
  attempts ignored). A capture `Read` error on the live mic turns the mic off and reports
  `microphone is unavailable: <cause>` in `voice.state` (`voice.runtime`, dismissible below the
  panel, no `Retry`).
- Playback requests 48 kHz stereo as the desired format; the adapter reports the negotiated
  `PlaybackStream.Info()` and the pipeline converts clips to it, so the device format is not assumed.

## TTS phrase length

- Settings → Voice has the "Phrase length limit" slider (20–1000 runes, step 10, default 120) with a
  live `<N> characters` readout ([settings.md](settings.md)). The soft limit makes Lily wait until at
  least that many characters of a reply are buffered, then speak up to the next sentence boundary.
- Applies from the next voice reply; an in-flight reply keeps its current splitter. Streaming TTS is the
  backend; there is no other visible feedback.

## Errors

- The panel renders voice errors below the panel body as full-width `ErrorNotice`s
  (`role="alert"`, explanation visible immediately, native `Details` only when a bounded original
  diagnostic exists, no truncation, no toasts or modals):
  - failed `GetVoiceStatus` → `voice.status` with `Retry` (`loadStatus`, `Retrying…` while
    loading) — the only voice error with `Retry`;
  - `voice.state` runtime errors, mic-intent rejections and capture errors → `voice.runtime`,
    dismiss `X` only, no `Retry`; Go reports state transitions;
  - failed `StopPlayback` → `voice.stopPlayback`: explanation "Could not stop Lily's speech.",
    action "Try again from the voice panel.", dismiss only.
  No duplicate live announcements are rendered; Audio-tab monitor errors stay in Audio.
- Missing active STT/TTS profile, TTS/synthesis failure (`SpeakingFailed` from `speaking`),
  transcription failure or a failed `SetMicIntent` call are reported by Go in `voice.state`; the
  session returns to `listening` (or `idle` if mic off). A failed `GetVoiceStatus` is separate
  (`voice.status`) and has `Retry`.
- Provider and empty-LLM-reply failures are reported once through `reply.failed` in chat (the
  failed reply notice in [chat.md](chat.md#message-thread)), while the voice state transition is
  emitted without a duplicate `voice.state` error. A playback failure that aborts a reply before its
  stream terminal emits `reply.cancelled` so chat reconciles, and the playback error itself stays in
  `voice.state`. Stop playback and Lily-voice suppression never emit `reply.cancelled`.
- Item 61 wording policy applies: English explanation/action copy from the closed `UiFailure`
  operations, `Details` only for a real bounded original message string (plain text, untranslated),
  no guessed cause, no `Retry` when the fix is an action. `Stop` is a status, not an error.
- Mic off never cancels the current reply. The stream is never blocked by voice: deltas render
  incrementally, status is a separate panel, the chat stays scrollable.
- **Voice unavailable** (`!cgo` stub — builds are CGO-only): `GetVoiceStatus().available=false`,
  `GetAudioDevices()` reports unavailable with empty lists, `StartMicMonitor` returns an error, a
  microphone-on `SetMicIntent` returns an error, empty-id Off is accepted. The UI hides/disables
  voice controls from backend status, not a frontend build flag: the panel shows a disabled
  factual mic control with the unavailable reason (or the status error notice with `Retry`); the
  Audio tab shows the unavailable note and disables its controls. User-disabled capabilities are
  distinct: `Microphone` off removes the mic control and meter; `Lily's voice` off keeps voice
  input working.

## Voice states

| State | UI |
|---|---|
| mic off, capabilities on, idle (voice available) | Chat panel collapsed to the neutral 40×40 mic button; Settings panel hidden |
| mic on, listening/capturing/transcribing | panel expanded; mic control active/accent with `Mic on` after confirmation; cycle label and level mini-meter (confirmed capture + microphone on) |
| connecting / cancelling | `Connecting microphone…` neutral cancellable (`Cancel microphone connection`); `Cancelling microphone connection…` neutral disabled |
| stopping capture | `Mic on` + `Stopping…`, repeat clicks disabled until confirmed off |
| thinking / speaking (mic off) | panel keeps showing the reply; mic off never cancels it; playback continues; `Stop playback` only while `playbackMessageId` is set |
| speaking with barge-in (`bargeIn=true`) | capture stays active; "Deciding how to respond…" while `arbitrating`; secondary `Barge-in: Lily stopped/continued/retorted` only when it happened; a stopped/suppressed reply silently normalizes instead of showing false `Speaking…` |
| mic intent pending | control shows effective on (`micDesired \|\| micEnabled`); Off stays reachable while capture opens; a pending disable stays disabled; `false` ack/error reconciles actual; superseded acks ignored |
| user `Microphone` off | mic control and level meter removed; Audio input select/meter disabled with `Microphone is off in Settings → Voice.`; output controls usable |
| both voice capabilities off, settled | plain text UI (`Stop playback`/pending errors still surface if present) |
| voice unavailable | disabled factual mic control with "Voice is unavailable in this build" (or "Voice is unavailable" after failed status); status failure → `voice.status` notice + `Retry` |
| voice error | `voice.runtime` dismissible notice below the panel, no `Retry`; state returns from Go; capture-error `voice.state` with `micEnabled=false` clears desired on |

## Limitations and pending gates

- **Hardware gate**: `bargeIn` stays default off until the manual hardware smoke gate passes; turn it
  off for half-duplex if Lily still interrupts herself on some hardware. A headset's hardware mute
  switch is invisible to the backend — while muted there is no echo and no near-end speech.
  **Default barge-in on (item 55, carrying item 45's default interruption behavior)**: the owner
  decision is default barge-in on (interrupting Lily counts as a new message); `bargeIn` default
  stays `false` until the echo-cancellation fix (in progress) and the manual P6 hardware
  verification pass. This is an implementation dependency, not an open owner question; on the
  owner's hardware Lily's own phrase leaked at 100% volume and caused a yield.
- **Echo-dominance gate**: [ADR-0019 echo-dominance gate](../decisions/0019-echo-dominance-gate.md) is
  Shadow-only developer instrumentation (off by default, no muting, no user-visible control); hardware
  measurement P3/P6 is pending and only owner evidence changes the gate.
- Calibration and tuning limits are owned by [echo-cancellation.md](../architecture/echo-cancellation.md) —
  [Known limitations](../architecture/echo-cancellation.md#known-limitations).
- **Non-blocking stream**: deltas render incrementally; voice status is a separate panel.
- **Future**: wake-word, streaming STT, a TTS voice picker when a provider exposes voices,
  message queue above the voice panel (items 42/59, [message-queue](../features/message-queue.md)),
  Russian localization (item 47). No extra voice screens: controls live in chat and Settings.
- `Stop playback` is scoped to spoken replies of the current turn; a new reply starts a fresh
  playback identity. The mock exposes automatic capture levels, permission enforcement and
  `lily.voice.mockStopPlaybackError=1`.

## Verification and pending gates

- Rules rely on `frontend/src/features/voice/**` (`VoicePanel`, `VoiceLevelMeter`,
  `useVoiceMicLevel`, `voicePanelMode.ts`, `useVoiceEvents.ts`), `stores/voiceStore.ts`,
  `stores/voiceLifecycle.ts` and `stores/chatVoiceCoordinator.ts`. `node:test` covers
  `voiceLifecycle.test.ts`, `voicePanelMode.test.ts`, `chatVoiceCoordinator.test.ts`,
  `settingsDraft.test.ts`, `settingsSave.test.ts` and `lib/uiFailure.ts` (including
  `voice.stopPlayback` copy); component and DOM-level voice UI behaviour is verified by review
  and mock browser checks until component tests exist ([testing.md](../standards/testing.md)).
- Backend capability/stop/level behaviour is covered by `internal/voice/app/capabilities_test.go`,
  `monitor_test.go`, `internal/voice/domain/voice_session_test.go`,
  `internal/bootstrap/app_voice_reconcile_test.go` and
  [ADR-0026](../decisions/0026-voice-capabilities-playback-suppression-and-metering.md).
- Voice timing, hardware and measurement verification follow [testing-voice.md](../standards/testing-voice.md);
  the manual hardware smoke gate above is the remaining UX-relevant gate.

## References

- [ADR-0007 barge-in arbiter](../decisions/0007-barge-in-arbiter.md),
  [ADR-0013 echo cancellation](../decisions/0013-echo-cancellation.md),
  [ADR-0015 audio devices and mic monitor](../decisions/0015-audio-devices-and-mic-monitor.md),
  [ADR-0018 TTS phrase length limit](../decisions/0018-tts-phrase-limit.md),
  [ADR-0019 echo-dominance gate](../decisions/0019-echo-dominance-gate.md),
  [ADR-0023 move the active exchange](../decisions/0023-move-exchange-on-create-conversation.md),
  [ADR-0026 independent voice capabilities, playback suppression and conversational metering](../decisions/0026-voice-capabilities-playback-suppression-and-metering.md)
- [audio-pipeline.md](../architecture/audio-pipeline.md) — voice lifecycle and playback;
  [barge-in.md](../architecture/barge-in.md);
  [echo-cancellation.md](../architecture/echo-cancellation.md) —
  [Known limitations](../architecture/echo-cancellation.md#known-limitations)
- [settings.md](settings.md) ([Advanced tab](settings.md#advanced-tab), [Voice tab](settings.md#voice-tab));
  [chat.md](chat.md); [ui-ux.md](ui-ux.md);
  [frontend-state.md](../standards/frontend-state.md#errors-and-diagnostics)
- [product-decisions.md](../product-decisions.md) — items 45, 48–50, 54–55, 58, 61
