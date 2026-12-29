# Voice Experience

Status: Current
Scope: microphone, playback and interruption experience — mic enable/disable semantics, the main
window's inline voice controls in the Chat composer and the Settings bottom panel, voice
capabilities in Settings, barge-in feedback, stop playback, spoken-reply selection, live voice
reply activity, the input-level meters, echo/noise suppression controls as the user meets them, TTS
phrase limit experience and pending hardware gates. Control-level detail is in
[settings.md](settings.md); shared UX in [ui-ux.md](ui-ux.md);
backend contracts in [voice-contracts.md](../architecture/voice-contracts.md) and
[audio-pipeline.md](../architecture/audio-pipeline.md).

## Voice panel

The voice surface is owned by the main window (`App`), not by `ChatScreen` or `SettingsScreen`.
`App` mounts one `VoicePanel` instance and passes it to both screens:

- **Chat**: passed as `voiceControl` through `ChatScreen` to `Composer`, rendered inline in the
  composer control row below the input card, on the left (right side: `ContextIndicator` + global
  LLM profile selector + transient `Applying profile…` hint). Full-width voice error notices wrap
  below the row; the chat header carries no voice elements. There is no separate voice panel above
  the composer. The `VoicePanel` Chat branch renders only controls/status/errors (no Settings panel
  frame).
- **Settings**: `SettingsScreen` `bottomPanel` slot, placed above the save footer and outside the
  scrolling content; it is also rendered in the settings loading branch and the `settings.load`
  error branch. Settings keeps its existing panel layout, `Mic on`/`Mic off` toggle, solid-bar meter
  and visibility rules unchanged.

Chat inline layout:

- **Idle, microphone permitted, mic off**: a pill button with `Mic` icon + visible `Dictate`,
  accessible name `Dictate — turn microphone on`. Clicking turns the microphone on. Disabled
  cases carry the reason in the title and via `aria-describedby`: no conversation "Select or create
  a conversation first"; locked "This conversation is being deleted"; status loading "Loading voice
  status…"; technical unavailability "Voice is unavailable in this build" or "Voice is unavailable"
  after a failed status request; global profile switch pending "Applying the selected LLM
  profile…". When the global `Microphone` capability is off the pill and meter are hidden; both
  capabilities off and settled gives a plain text composer. User disable and technical
  unavailability stay distinct.
- **Confirmed mic on**: a destructive/recording-styled pill (`Mic` icon + visible `Stop`, readable
  in light/dark, border/bg/text-destructive tint) with accessible name `Stop — turn microphone
  off`; clicking turns the microphone off. The Chat mic is an action button and has no
  `aria-pressed` (the Settings mic stays a toggle with `aria-pressed`).
- **Recording visual**: a destructive dot and a horizontal dashed level meter
  (`VoiceDashedLevelMeter`), shown in Chat only when the microphone capability is on, the mic is
  confirmed on and the control is expanded. It follows `voice.micLevel` at ~10 Hz; the dashed track
  is destructive-tinted with a lit prefix proportional to the level, static gradients with no pulse
  animation, `aria-hidden`, `pointer-events-none`, not announced. Only the meter subscribes through
  the shared `useVoiceMicLevelEvents`; no new backend events. Settings keeps the solid-bar
  `VoiceLevelMeter`.
- **Connecting**: a neutral icon-only loader pill, cancellable, accessible name/title `Cancel
  microphone connection`, status `Connecting microphone…`. **Cancelling** (pending disable before
  confirm): a neutral disabled loader pill (no `Dictate`/`Mic off`) with status, accessible name and
  title `Cancelling microphone connection…`. **Stopping** a confirmed mic keeps the destructive
  `Stop` pill disabled (`aria-disabled`) and shows `Stopping…`; it does not flip to `Dictate` before
  the backend acknowledges.
- **Active states**: a compact state icon plus the visible cycle label (`Listening…`, `Capturing
  speech…`, `Transcribing…`, `Deciding how to respond…`, `Thinking…`, `Speaking…`) in one
  `role="status" aria-live="polite"` region. The secondary interruption line `Barge-in: Lily
  stopped` / `Lily continued` / `Lily retorted` appears only when one happened (transcript in the
  title). `Stop playback` appears only while `playbackMessageId` is set. Errors render full-width
  below the composer control row through the existing `ErrorNotice` operations; there is one status
  region and no duplicate live announcements. Playback, status and errors still work while the
  microphone capability is off.
- **Settings screen**: unchanged — visible only while a voice session is active, connecting, or
  needs attention (an error or interruption); hidden when the microphone is off and no session is
  active; 40×40 mic toggle with actual `Mic on`/`Mic off` state and solid-bar meter; cannot enable
  a new capture. Journal gets no voice controls.
- **Focus**: the voice controls never steal focus. In both screens, if `Stop playback` disappears
  and focus fell to `body`, focus moves to the mic pill (when not disabled), then the voice root,
  then `#chat-composer` / `settings-content`.
- **Layout adaptation**: the Chat control row and Settings panel use wrapping flex layouts, so
  narrow widths wrap without overflow and no labels or errors are clipped. There is no separate
  compact mode or compact-width threshold in Chat; Settings keeps its existing compact/wrap rules.

Connecting and capture states:

- In Chat the connecting pill becomes a cancellable `Cancel microphone connection` control; a
  pending disable shows the neutral disabled `Cancelling microphone connection…` pill until the
  backend confirms, so `Dictate` never appears before disable is acknowledged. In Settings,
  `Connecting microphone…` is concrete through the panel status, the mic control activates a higher
  sequence Off while the open is pending, and the primary accent and `Mic on` appear only after
  capture is confirmed (`micEnabled`).
- While stopping an active capture, Chat keeps the disabled destructive `Stop` pill with
  `Stopping…`; Settings keeps `Mic on` with `· Stopping…` and disables repeat clicks. The mic state
  is independent of the turn cycle.
- In Settings the mic control is static `Mic off` when the mic is off while Lily is still
  thinking/speaking; Settings does not offer enabling a new capture.
- User disable is distinguished from technical unavailability: a permitted but unavailable voice
  backend shows a disabled factual mic control with its reason (`Voice is unavailable in this
  build`, or `Voice is unavailable` after a failed status request); with `Microphone` off the
  control and meter are removed entirely.

## Microphone control

- **Single activation point**: the voice mic control calls `VoiceService.SetMicIntent(sequence,
  conversationID)` through `voiceStore`. Chat presents it as an action pill (`Dictate — turn
  microphone on` / `Stop — turn microphone off`, no `aria-pressed`); Settings presents it as a
  toggle (`Mic on`/`Mic off`, accessible name "Turn microphone on"/"Turn microphone off",
  `aria-pressed`). A connecting control is "Cancel microphone connection" and cancelling uses
  "Cancelling microphone connection…". The intent carries the open conversation id for on (it must
  exist: new conversations come from the model's `create_conversation` app tool — on a committed
  exchange move `conversation.created` selects the destination and moves the mic target with it —
  or the UI "Create conversation" action) and an empty id for off.
- The control treats `micDesired || micEnabled` as on, so Off stays reachable while capture is
  still opening; a pending disable keeps it disabled until ack or error. While a global LLM profile
  switch is pending, Chat blocks starting a new capture (`Dictate` disabled with reason `Applying
  the selected LLM profile…`); an active capture/Stop stays usable, and an already-running capture
  can still produce a voice turn that reads the old backend profile at turn start (accepted race, no
  backend coordination).
- Disabled reasons shown as title/description: "Select or create a conversation first" when the
  mic is off and no conversation is active; "This conversation is being deleted" while locked;
  "Loading voice status…" before the status loads; "Voice is unavailable in this build" on an
  unavailable backend, "Voice is unavailable" after a failed status request; "Applying the selected
  LLM profile…" while a global profile switch is pending in Chat. The control never puts raw
  backend error text in its title; errors appear in the voice notices.
- When the global `Microphone` capability is off, mic intents fail closed in the backend
  (`ErrMicrophoneDisabled`); the control has no mic button, and the Audio-tab monitor is disabled.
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

- The Chat inline status region (and the Settings panel center) shows `listening → capturing →
  transcribing → arbitrating → thinking → speaking`, fed only by `voice.state` events `{state,
  sessionId, conversationId, micEnabled, playbackMessageId, error?}` from Go; no UI timers or
  guesses.
- Labels: "Listening…", "Capturing speech…", "Transcribing…", "Deciding how to respond…",
  "Thinking…", "Speaking…". Chat shows the mic action (`Dictate`/`Stop`) independently of the
  cycle; Settings shows `Mic on`/`Mic off` independently of the cycle. One `role="status"
  aria-live="polite"` region carries the cycle, interruption secondary line and status; no
  duplicate announcements.
- Interruption feedback: the secondary line `Barge-in: Lily stopped/continued/retorted` (with the
  transcript in the title) is shown only when an interruption happened and is cleared on idle,
  listening, a new capture, or a fresh idle/listening state; `arbitrating` shows "Deciding how to
  respond…" while the decision model runs. `voice.interruption {sessionId, conversationId,
  decision, transcript}` (legacy `emotion`/`style`/`retort` fields removed; a Go contract test
  pins the payload fields).
- **Spoken reply selection**: speech eligibility follows reply structure
  ([audio-pipeline.md](../architecture/audio-pipeline.md#speech-eligibility-and-live-voice-activity),
  [ADR-0027](../decisions/0027-reply-activity-and-provider-independent-tts.md)). The first
  technical round can be heard while it arrives and its buffered tail flushes at a tool-call
  boundary without interrupting playback; later-round text is shown in chat but not spoken live,
  and only the confirmed final text of a successfully completed reply is spoken once after
  completion. A first-round-equals-final reply is spoken once; a successful action-only reply adds
  no speech and is not an error; failed/cancelled replies speak no final text; a truly empty reply
  still fails. Voice replies show the same live reply activity summary and entries as text
  (reasoning, tool snapshots and activity arrive live, not only at completion); copy, entries and
  accessibility are owned by [chat.md](chat.md#reply-activity). Barge-in triggers, fallback,
  stop-playback and Lily's voice suppression are unchanged.

## Stop playback

- `Stop playback` appears only when `voice.state`/status reports a `playbackMessageId` (the
  assistant message whose speech is playing): inline in the Chat control row or on the right of
  the expanded Settings panel. It calls `VoiceService.StopPlayback(messageID)` through
  `voiceStore.stopPlayback`.
- It stops Lily's speech for that assistant message immediately without cancelling LLM generation,
  disabling the microphone or emitting `reply.cancelled`: the reply keeps streaming and persists,
  and the session moves to `Thinking…` until the reply finishes (then `Listening…`/`idle`). The
  header `Stop` remains the generation stop. A failed stop shows the dismiss-only
  `voice.stopPlayback` error below the voice controls.
- `Lily's voice` off in Settings uses the same speech-stop path: the current spoken reply is
  silenced and later replies are silent (voice input keeps working); generation and chat replies
  still complete. Enabling it again does not voice an already-silent reply.

## Barge-in and interruption

- **Switch**: Settings → Advanced → Interruptions "Voice barge-in (hands-free)" (`bargeIn`, default on
  for fresh and legacy-missing settings; explicit saved `false` honored) —
  [settings.md](settings.md#advanced-tab). Off is the half-duplex fallback: speech during Lily's
  reply is ignored. No new interruption preference exists; the Decision model and decision/retort
  prompts sit beside the switch, and with barge-in on and no Decision model selected Lily stops
  speaking and treats what you say as a new message. Default barge-in on is item 55, implemented
  for single-user preproduction by item 64 (see Limitations and pending gates).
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
- **Chat recording indicator**: a destructive dot and the dashed `VoiceDashedLevelMeter` in the
  composer control row (`aria-hidden="true"`, non-clickable, static gradients with no pulse
  animation, not announced), shown only during confirmed capture with the `Microphone` capability
  on. Settings keeps the calm solid-bar input-level mini-meter in the expanded Settings panel under
  the same capability/capture condition. Both follow `voice.micLevel` (normalized 0..1, ~10 Hz) and
  are not replayed after reconnect. Backend capture publishes the level automatically without
  starting the Audio-tab monitor.
- **Subscription rule**: `voice.micLevel` is subscribed only by the small meter components
  (shared ref-counted `useVoiceMicLevelEvents` in the Chat dashed meter, the Settings panel meter
  and the Audio-tab meter), not at `App` level or by the whole panel.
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
  voice controls, no `Retry`).
- Playback requests 48 kHz stereo as the desired format; the adapter reports the negotiated
  `PlaybackStream.Info()` and the pipeline converts clips to it, so the device format is not assumed.

## TTS phrase length

- Settings → Voice has the "Phrase length limit" slider (20–1000 runes, step 10, default 120) with a
  live `<N> characters` readout ([settings.md](settings.md)). The soft limit makes Lily wait until at
  least that many characters of a reply are buffered, then speak up to the next sentence boundary.
- Applies from the next voice reply; an in-flight reply keeps its current splitter. Streaming TTS is the
  backend; there is no other visible feedback.

## Errors

- The voice controls render voice errors below the voice controls (full-width below the
  composer control row in Chat; below the panel body in Settings), using full-width `ErrorNotice`s
  (`role="alert"`, explanation visible immediately, native `Details` only when a bounded original
  diagnostic exists, no truncation, no toasts or modals):
  - failed `GetVoiceStatus` → `voice.status` with `Retry` (`loadStatus`, `Retrying…` while
    loading) — the only voice error with `Retry`;
  - `voice.state` runtime errors, mic-intent rejections and capture errors → `voice.runtime`,
    dismiss `X` only, no `Retry`; Go reports state transitions;
  - failed `StopPlayback` → `voice.stopPlayback`: explanation "Could not stop Lily's speech.",
    action "Try again from the voice controls.", dismiss only.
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
  incrementally, status sits in the Chat composer control row (or Settings panel), the chat stays
  scrollable.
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
| mic off, capabilities on, idle (voice available) | Chat inline pill `Dictate` (disabled with reason when not permitted); Settings panel hidden |
| mic on, listening/capturing/transcribing | Chat destructive `Stop` pill + destructive dot and dashed meter; Settings expanded panel with `Mic on` toggle and solid mini-meter; cycle label in one status region |
| connecting / cancelling | Chat neutral loader pill (`Cancel microphone connection`) / neutral disabled loader pill; Settings `Connecting microphone…` cancellable / `Cancelling microphone connection…` disabled; status label |
| stopping capture | Chat keeps disabled destructive `Stop` pill + `Stopping…`; Settings keeps `Mic on` + `Stopping…`; repeat clicks disabled until confirmed off |
| profile switch pending (Chat) | `Dictate` disabled with reason `Applying the selected LLM profile…`; active capture/Stop and `Stop playback` stay usable; Settings unchanged |
| thinking / speaking (mic off) | voice controls keep showing status/reply; mic off never cancels it; playback continues; `Stop playback` only while `playbackMessageId` is set |
| speaking with barge-in (`bargeIn=true`) | capture stays active; "Deciding how to respond…" while `arbitrating`; secondary `Barge-in: Lily stopped/continued/retorted` only when it happened; a stopped/suppressed reply silently normalizes instead of showing false `Speaking…` |
| mic intent pending | control treats effective on (`micDesired \|\| micEnabled`); Off stays reachable while capture opens; a pending disable stays disabled; `false` ack/error reconciles actual; superseded acks ignored |
| user `Microphone` off | Chat mic pill and meter removed; Settings mic control and meter removed; Audio input select/meter disabled with `Microphone is off in Settings → Voice.`; output controls usable |
| both voice capabilities off, settled | plain text composer (`Stop playback`/pending errors/status still surface if present) |
| voice unavailable | disabled factual mic control with "Voice is unavailable in this build" (or "Voice is unavailable" after failed status); status failure → `voice.status` notice + `Retry` |
| voice error | `voice.runtime` dismissible notice below the voice controls, no `Retry`; state returns from Go; capture-error `voice.state` with `micEnabled=false` clears desired on |

## Limitations and pending gates

- **Hardware gate**: progressive Sparse→Speex hybrid AEC runs in normal Lily immediately with no
  feature flag (item 64); `bargeIn` defaults on for fresh and missing settings, and an explicit
  saved `false` is honored. Turn it off for half-duplex if Lily still interrupts herself on some
  hardware. A headset's hardware mute switch is invisible to the backend — while muted there is no
  echo and no near-end speech. P3/P6 owner-hardware verification is still pending before hardware
  acceptance (combined hybrid only; Sparse-only trials do not verify it); no automatic microphone
  opening. Noise suppression affects the Speex path only and not Sparse until handoff, potentially
  indefinitely; post-handoff mechanics belong to
  [echo-cancellation.md](../architecture/echo-cancellation.md#progressive-hybrid-cancellation-current).
- **Echo-dominance gate**: [ADR-0019 echo-dominance gate](../decisions/0019-echo-dominance-gate.md) is
  Shadow-only developer instrumentation (off by default, no muting, no user-visible control).
  Hybrid evidence is unsupported/zero, so the gate stays off; P3/P6 owner-hardware verification is
  pending before hardware acceptance, `EchoGateEnforce` stays rejected, and valid mixed evidence
  remains open.
- Calibration and tuning limits are owned by [echo-cancellation.md](../architecture/echo-cancellation.md) —
  [Known limitations](../architecture/echo-cancellation.md#known-limitations).
- **Non-blocking stream**: deltas render incrementally; voice status sits in the composer control
  row (Chat) or panel (Settings).
- **Future**: wake-word, streaming STT, a TTS voice picker when a provider exposes voices,
  message queue above the composer (items 42/59, [message-queue](../features/message-queue.md)),
  Russian localization (item 47). No extra voice screens: controls live in the chat composer and
  Settings.
- `Stop playback` is scoped to spoken replies of the current turn; a new reply starts a fresh
  playback identity. The mock exposes automatic capture levels, permission enforcement and
  `lily.voice.mockStopPlaybackError=1`.

## Verification and pending gates

- Rules rely on `frontend/src/features/voice/**` (`VoicePanel`, `VoiceDashedLevelMeter`,
  `VoiceLevelMeter`, `useVoiceMicLevel`, `voicePanelMode.ts`, `useVoiceEvents.ts`),
  `stores/voiceStore.ts`, `stores/voiceLifecycle.ts`, `stores/chatVoiceCoordinator.ts`,
  `features/chat/llmProfileSelector.ts`, `stores/profileSwitch.ts` and the voice gate in
  `Composer.tsx`. `node:test` covers `voiceLifecycle.test.ts`, `voicePanelMode.test.ts`,
  `profileSwitch.test.ts`, `llmProfileSelector.test.ts`, `chatVoiceCoordinator.test.ts`,
  `settingsDraft.test.ts`, `settingsSave.test.ts` and `lib/uiFailure.ts` (including the
  `voice.stopPlayback` copy); component and DOM-level voice UI behaviour is verified by review
  and mock browser checks until component tests exist ([testing.md](../standards/testing.md)).
- Backend capability/stop/level behaviour is covered by `internal/voice/app/capabilities_test.go`,
  `monitor_test.go`, `internal/voice/domain/voice_session_test.go`,
  `internal/bootstrap/app_voice_reconcile_test.go` and
  [ADR-0026](../decisions/0026-voice-capabilities-playback-suppression-and-metering.md). Speech
  eligibility and live voice activity are covered by
  `internal/voice/app/{speech_policy_test,speech_policy_flow_test,activity_live_test}.go`,
  `internal/conversation/app/speech_signals_test.go` and fake voice end-to-end
  `internal/bootstrap/speech_flow_e2e_test.go`
  ([ADR-0027](../decisions/0027-reply-activity-and-provider-independent-tts.md)); real providers,
  audio hardware, the native desktop shell and a live database remain unverified.
- Voice timing, hardware and measurement verification follow [testing-voice.md](../standards/testing-voice.md);
  the owner-hardware P3/P6 verification above (combined hybrid; `bargeIn` default on per item 64)
  is the remaining UX-relevant verification.

## References

- [ADR-0007 barge-in arbiter](../decisions/0007-barge-in-arbiter.md),
  [ADR-0013 echo cancellation](../decisions/0013-echo-cancellation.md),
  [ADR-0015 audio devices and mic monitor](../decisions/0015-audio-devices-and-mic-monitor.md),
  [ADR-0018 TTS phrase length limit](../decisions/0018-tts-phrase-limit.md),
  [ADR-0019 echo-dominance gate](../decisions/0019-echo-dominance-gate.md),
  [ADR-0023 move the active exchange](../decisions/0023-move-exchange-on-create-conversation.md),
  [ADR-0026 independent voice capabilities, playback suppression and conversational
  metering](../decisions/0026-voice-capabilities-playback-suppression-and-metering.md),
  [ADR-0027 reply activity and provider-independent TTS](../decisions/0027-reply-activity-and-provider-independent-tts.md)
- [audio-pipeline.md](../architecture/audio-pipeline.md) — voice lifecycle and playback;
  [barge-in.md](../architecture/barge-in.md);
  [echo-cancellation.md](../architecture/echo-cancellation.md) —
  [Known limitations](../architecture/echo-cancellation.md#known-limitations)
- [settings.md](settings.md) ([Advanced tab](settings.md#advanced-tab), [Voice tab](settings.md#voice-tab));
  [chat.md](chat.md); [ui-ux.md](ui-ux.md);
  [frontend-state.md](../standards/frontend-state.md#errors-and-diagnostics)
- [product-decisions.md](../product-decisions.md) — items 45, 48–50, 54–55, 58, 61, 63–64
