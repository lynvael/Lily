# Voice Experience

Status: Current
Scope: microphone, playback and interruption experience — mic semantics, inline voice controls in
Chat and Settings, voice capabilities, barge-in feedback, stop playback, spoken-reply selection,
live voice reply activity, input-level meters, suppression controls as seen by the user, TTS phrase
limit and pending hardware gates. Control detail: [settings.md](settings.md); shared UX:
[ui-ux.md](ui-ux.md); backend contracts: [voice-contracts.md](../architecture/voice-contracts.md),
[audio-pipeline.md](../architecture/audio-pipeline.md).

## Voice panel

The voice surface is owned by the main window, not by `ChatScreen` or `SettingsScreen`; one
`VoicePanel` instance is passed to both screens.

- **Chat**: inline in the composer control row below the input card, on the left (right:
  `ContextIndicator` + global LLM profile selector + transient `Applying profile…` hint). Full-width
  voice error notices wrap below the row; the chat header carries no voice elements; there is no
  separate voice panel above the composer. The Chat branch renders only controls/status/errors.
- **Settings**: `bottomPanel` slot above the save footer, outside the scrolling content, also
  rendered in the settings loading and `settings.load` error branches; keeps its existing panel
  layout, `Mic on`/`Mic off` toggle, solid-bar meter and visibility rules.
- **Idle, permitted, mic off**: pill with `Mic` icon + visible `Dictate`, accessible name `Dictate —
  turn microphone on`; clicking turns the mic on. Disabled cases carry the reason in the title and
  `aria-describedby`: status loading "Loading voice status…"; technical unavailability "Voice is
  unavailable in this build" or "Voice is unavailable" after a failed status request; profile
  switch pending "Applying the selected LLM profile…". There is no conversation prerequisite
  (target-free single dialogue). With the global `Microphone`
  capability off the pill and meter are hidden; both capabilities off and settled gives a plain text
  composer (`Stop playback`, pending errors/status still surface if present). User disable and
  technical unavailability stay distinct.
- **Confirmed mic on**: destructive/recording-styled pill (`Mic` icon + visible `Stop`, readable in
  light/dark) with accessible name `Stop — turn microphone off`; clicking turns the mic off. The
  Chat mic is an action button without `aria-pressed` (the Settings mic stays a toggle with
  `aria-pressed`). A destructive dot and horizontal dashed level meter show in Chat only while the
  microphone capability is on, the mic is confirmed on and the control is expanded: destructive-tinted
  track with a lit prefix proportional to the level, following `voice.micLevel` at ~10 Hz, static
  gradients with no pulse, `aria-hidden`, non-interactive, not announced.
- **Connecting/cancelling/stopping**: connecting is a neutral icon-only loader pill, cancellable,
  accessible name/title `Cancel microphone connection`, status `Connecting microphone…`. A pending
  disable shows a neutral disabled loader pill (no `Dictate`/`Mic off`) with status, name and title
  `Cancelling microphone connection…`. Stopping a confirmed mic keeps the destructive `Stop` pill
  disabled (`aria-disabled`) showing `Stopping…`; it never flips to `Dictate` before acknowledgement.
- **Active states**: a compact icon plus the visible cycle label (`Listening…`, `Capturing speech…`,
  `Transcribing…`, `Deciding how to respond…`, `Thinking…`, `Speaking…`) in one `role="status"
  aria-live="polite"` region. The secondary line `Barge-in: Lily stopped` / `Lily continued` /
  `Lily retorted` appears only when one happened (transcript in the title). `Stop playback` appears
  only while `playbackMessageId` is set. Playback, status and errors work while the microphone
  capability is off; one status region, no duplicate live announcements.
- **Settings**: visible only while a voice session is active, connecting or needs attention (error
  or interruption); hidden when the mic is off and no session is active; 40×40 mic toggle with actual
  `Mic on`/`Mic off` state and solid-bar meter; cannot enable new capture. Journal has no voice
  controls. In Settings the connecting status is concrete, the mic control activates a higher
  sequence Off while an open is pending, and accent/`Mic on` appear only after capture is confirmed;
  while stopping it keeps `Mic on` with `· Stopping…` and disables repeat clicks; when the mic is off
  while Lily thinks/speaks it is static `Mic off`. The mic state is independent of the turn cycle.
- **Focus**: voice controls never steal focus. If `Stop playback` disappears and focus fell to
  `body`, focus moves to the mic pill (when not disabled), then the voice root, then `#chat-composer`
  / `settings-content`.
- **Layout**: Chat control row and Settings panel wrap on narrow widths without overflow; no labels
  or errors are clipped. There is no Chat compact mode or threshold; Settings keeps its compact/wrap
  rules.

## Microphone control

- **Single activation point**: the mic control sends `SetMicIntent(sequence, enabled)`. Chat
  presents an action pill (`Dictate — turn microphone on` / `Stop — turn microphone off`, no
  `aria-pressed`); Settings presents a toggle (`Mic on`/`Mic off`, accessible name "Turn microphone
  on"/"Turn microphone off", `aria-pressed`). The intent is target-free (no conversation id): it
  turns microphone capture on or off for the one dialogue.
- The control treats `micDesired || micEnabled` as on, so Off stays reachable while capture opens; a
  pending disable stays disabled until ack or error. While a global profile switch is pending, Chat
  blocks starting capture (`Dictate` disabled with reason `Applying the selected LLM profile…`);
  active capture/Stop stays usable and an already-running capture can still read the old backend
  profile at turn start (accepted race).
- Disabled reasons (title/description): "Loading voice status…"; "Voice is unavailable in this
  build" or "Voice is unavailable" after a failed status request; "Applying the selected LLM
  profile…" (pending switch in Chat). The control never shows raw backend error text in its title;
  errors appear in the voice notices.
- When the global `Microphone` capability is off, mic intents fail closed in the backend and the
  Audio-tab monitor is disabled. VAD segmentation happens in Go; the UI stays on the chat screen:
  voice turns are ordinary messages, `reply.*` stream the answer, and `voice.transcript` reports
  recognized text in voice status; canonical chat messages appear through history reconciliation on
  `reply.started` and terminal events (a late transcript never adds a message)
  ([chat.md](chat.md)). When `available=false` (capture pipeline unavailable), mic and device
  controls are disabled, but text replies can still speak if TTS and audio output are wired. The
  mic control stays usable while a reply streams (a new turn is rejected, no queue).

## Mic on/off semantics

- Mic off means only "do not transcribe speech to text and do not send it to chat". It closes capture
  and makes barge-in impossible, but does **not** cancel Lily's current reply, playback or TTS and
  does **not** end the voice session; the answer keeps playing and the state moves to `idle` only
  after it finishes. Mic on makes capture/VAD active, including during `speaking` when barge-in is
  enabled.
- While the mic is on, capture belongs to the one dialogue; there is no conversation selection or
  target guard. `voice.state` drives actual state; a superseded/false intent reconciles desired
  state; a voice turn is always accepted only when no reply is active; the shared reader routes
  every reply to voice by admission sequence/origin ([frontend-state.md](../standards/frontend-state.md#voice-store-guards)).
- A `false` ack or error reconciles logical desired state to actual `micEnabled` and surfaces the
  error in the panel. A superseded intent is not an error; a newer state event or capture failure
  wins over an older ack; auto-disable clears desired even with an empty error unless a newer enable
  is pending.
- **TTS independence**: `Lily's voice` speaks replies from typed text and voice alike whenever it
  is enabled, independent of microphone state and of the one-dialogue admission state. Turning the
  mic off never suppresses text-reply synthesis; an accepted typed send after a terminal reply
  retires any residual playback of that reply as an interruption before the new turn speaks
  ([audio-pipeline.md](../architecture/audio-pipeline.md#cancellation-errors-backpressure)).
- There is no conversation move or target switch: voice turns, mic and playback belong to the one
  dialogue ([ADR-0028](../decisions/0028-one-lily-one-history.md)).

## Voice states and interruption feedback

- The Chat status region (and Settings panel center) shows `listening → capturing → transcribing →
  arbitrating → thinking → speaking`, fed only by `voice.state` events from Go; no UI timers. Labels:
  "Listening…", "Capturing speech…", "Transcribing…", "Deciding how to respond…", "Thinking…",
  "Speaking…". Chat shows the mic action independently of the cycle; Settings shows `Mic on`/`Mic off`
  independently. One `role="status" aria-live="polite"` region carries cycle, interruption line and
  status; no duplicate announcements.
- Interruption feedback: the secondary line `Barge-in: Lily stopped/continued/retorted` (transcript
  in title) shows only when an interruption happened and clears on idle, listening, a new capture or
  a fresh idle/listening state; `arbitrating` shows "Deciding how to respond…". `voice.interruption`
  carries `{sessionId, decision, transcript}` (no conversation ID; legacy `emotion`/`style`/`retort`
  removed; a Go contract test pins payload fields).
- **Spoken reply selection**: speech eligibility follows reply structure
  ([audio-pipeline.md](../architecture/audio-pipeline.md#speech-eligibility-and-live-voice-activity),
  [ADR-0027](../decisions/0027-reply-activity-and-provider-independent-tts.md)). The first technical
  round can be heard while arriving and its buffered tail flushes at a tool-call boundary without
  interrupting playback; later-round text shows in chat but is not spoken live, and only the
  confirmed final text of a successfully completed reply is spoken once after completion. A
  first-round-equals-final reply is spoken once; a successful action-only reply adds no speech and is
  not an error; failed/cancelled replies speak no final text; a truly empty reply still fails. Voice
  replies show the same live reply activity summary and entries as text (arriving live); copy,
  entries and accessibility belong to [chat.md](chat.md#reply-activity). Barge-in triggers, fallback,
  stop-playback and Lily-voice suppression are unchanged.

## Stop playback

- `Stop playback` appears only when `voice.state`/status reports a `playbackMessageId`: inline in the
  Chat control row or on the right of the expanded Settings panel. It calls
  `VoiceService.StopPlayback(messageID)`.
- It stops Lily's speech for that assistant message immediately without cancelling LLM generation,
  disabling the microphone or emitting `reply.cancelled`: the reply keeps streaming and persists, and
  the session moves to `Thinking…` until the reply finishes (then `Listening…`/`idle`). The header
  `Stop` remains the generation stop. A failed stop shows the dismiss-only `voice.stopPlayback` error
  below the voice controls.
- `Lily's voice` off uses the same speech-stop path: the current spoken reply is silenced and later
  replies are silent (voice input keeps working); generation and chat replies still complete.
  Re-enabling does not voice an already-silent reply.

## Barge-in and interruption

- **Switch**: Settings → Advanced → Interruptions "Voice barge-in (hands-free)" (`bargeIn`, default
  on for fresh and legacy-missing settings; explicit saved `false` honored) —
  [settings.md](settings.md#advanced-tab). Off is the half-duplex fallback: speech during Lily's
  reply is ignored. No new interruption preference exists; the Decision model and decision/retort
  prompts sit beside the switch, and with barge-in on and no Decision model selected Lily stops
  speaking and treats what you say as a new message. Default barge-in on is item 55, implemented for
  single-user preproduction by item 64 (see Limitations and pending gates).
- **When on**: you can speak while Lily speaks, with speakers or headphones; Lily's own voice is
  removed from the microphone. Echo cancellation is always on with the microphone (no off switch);
  mechanics, tuning and echo-processing limits:
  [barge-in.md](../architecture/barge-in.md),
  [echo-cancellation.md](../architecture/echo-cancellation.md)
  ([ADR-0013 echo cancellation](../decisions/0013-echo-cancellation.md)). Noise suppression controls:
  [settings.md](settings.md#voice-tab).
- **What you see**: a phrase spoken during playback either stops Lily and is answered, lets the
  current reply finish and answers afterwards, or receives an in-character retort (yield / continue /
  retort). No arbiter profile is selected by default; without one speech during `speaking` yields
  immediately. A stopped/suppressed reply never returns to a false `Speaking…` state during barge-in.
  Decision rules, arbiter fallback and batching: [barge-in.md](../architecture/barge-in.md).

## Level meter and settings capabilities

- **Voice controls card** (Settings → Voice): two independent persistent switches, `Microphone`
  (hint "For voice input. When off, the microphone button and input level meter are removed.") and
  `Lily's voice` (hint "For speaking replies aloud. Voice input keeps working when off."), both
  enabled by default ([settings.md](settings.md#voice-tab)). Both off gives a plain text UI.
- **Chat recording indicator**: destructive dot and dashed `VoiceDashedLevelMeter` in the composer
  control row (`aria-hidden="true"`, non-clickable, static gradients, no pulse, not announced),
  shown only during confirmed capture with the `Microphone` capability on. Settings keeps the calm
  solid-bar mini-meter in the expanded panel under the same condition. Both follow `voice.micLevel`
  (normalized 0..1, ~10 Hz) and are not replayed after reconnect. Backend capture publishes the level
  automatically without starting the Audio-tab monitor. `voice.micLevel` is subscribed only by the
  small meter components, not at `App` level or by the whole panel.
- **Audio tab gating**: committed `microphoneEnabled` off suppresses the Audio-tab monitor and
  disables the microphone input select and meter with reason `Microphone is off in Settings →
  Voice.` (also the meter hint), while speaker/output selection and output volume stay usable. A
  permitted but unavailable backend keeps the technical unavailable copy.

## Devices, monitor and playback

- Settings → Audio holds microphone/speaker selects, microphone level meter and output volume
  ([settings.md](settings.md#audio-tab)). Device IDs are opaque OS strings and may change on
  re-enumeration; a saved ID for an unplugged device stays selected as "Unavailable device — select
  another".
- Capture never falls back to another microphone; the failure is shown. Playback retries once with
  the system default device when the selected output is invalid/unavailable. The selected input
  applies from the next time the mic is turned on; the selected output from the next voice reply (a
  playing reply is not interrupted). Output volume applies immediately.
- The Audio-tab microphone level test follows `voice.micLevel` while the Audio tab is open and the
  microphone capability is on. During active capture the backend feeds the meter from that capture
  stream (the monitor only records device/tap intent; no second stream or ticker). Outside capture
  the monitor opens its own capture stream on the selected input for the duration of the tab, so an
  OS microphone-in-use indicator may appear; the meter is best-effort and not replayed after
  reconnect.
- Audio errors stay local to the Audio card: device-list failure `ErrorNotice` (`audio.devices`,
  `Retry` reloads devices only); monitor start / `voice.micLevel` error `ErrorNotice`
  (`audio.monitor`, `Retry` only while audio is usable); live volume failure `ErrorNotice`
  (`audio.volume`, `Retry` repeats the live call with the current value; stale attempts ignored). A
  capture `Read` error turns the mic off and reports `microphone is unavailable: <cause>` in
  `voice.state` (`voice.runtime`, dismissible below the voice controls, no `Retry`).
- Playback requests 48 kHz stereo as the desired format; the adapter reports the negotiated
  `PlaybackStream.Info()` and the pipeline converts clips to it, so the device format is not assumed.

## TTS phrase length

- Settings → Voice has the "Phrase length limit" slider (20–1000 runes, step 10, default 120) with a
  live `<N> characters` readout ([settings.md](settings.md)). The soft limit makes Lily wait until at
  least that many characters of a reply are buffered, then speak up to the next sentence boundary.
  Applies from the next voice reply; an in-flight reply keeps its current splitter. Streaming TTS is
  the backend; there is no other visible feedback.

## Errors

- Voice errors render below the voice controls (full-width below the composer control row in Chat;
  below the panel body in Settings) as full-width `ErrorNotice`s (`role="alert"`, explanation visible
  immediately, native `Details` only for a real bounded original diagnostic, no truncation, no toasts
  or modals):
  - failed status request → `voice.status` with `Retry` (disabled/`Retrying…` while loading) — the
    only voice error with `Retry`;
  - `voice.state` runtime errors, mic-intent rejections and capture errors → `voice.runtime`, dismiss
    `X` only, no `Retry`; Go reports state transitions;
  - failed `StopPlayback` → `voice.stopPlayback`: "Could not stop Lily's speech." / "Try again from
    the voice controls.", dismiss only.
  No duplicate live announcements; Audio-tab monitor errors stay in Audio.
- Missing active STT/TTS profile, TTS/synthesis failure (`SpeakingFailed` from `speaking`),
  transcription failure or a failed `SetMicIntent` are reported by Go in `voice.state`; the session
  returns to `listening` (or `idle` if mic off). A failed status request is separate
  (`voice.status`) and has `Retry`.
- Provider and empty-LLM-reply failures are reported once through `reply.failed` in chat, while the
  voice state transition is emitted without a duplicate `voice.state` error. A playback failure that
  aborts a reply before its stream terminal emits `reply.cancelled` so chat reconciles; the playback
  error stays in `voice.state`. Stop playback and Lily-voice suppression never emit `reply.cancelled`.
- Shared wording policy: item 61 ([ui-ux.md](ui-ux.md#errors-and-feedback)); `Stop` is a status, not
  an error. Mic off never cancels the current reply; the stream is never blocked by voice: deltas
  render incrementally, status sits in the composer control row (or Settings panel), the chat stays
  scrollable.
- **Voice unavailable** (`!cgo` stub — builds are CGO-only, or a VAD/ONNX/capture-pipeline failure):
  status reports unavailable, audio devices cannot be listed, monitor start and microphone-on
  intents error, Off is accepted. The UI hides/disables voice controls from backend status, not a
  frontend build flag: a disabled factual mic control with the unavailable reason (or the status
  error notice with `Retry`); the Audio tab shows the unavailable note and disables its controls.
  When only capture is unavailable (VAD init failed) but TTS and audio output are wired, typed
  replies still speak and `Stop playback` still works while capture/device controls stay disabled.
  User-disabled capabilities stay distinct: `Microphone` off removes the mic control and meter;
  `Lily's voice` off keeps voice input working.

## Limitations and pending gates

- **Hardware gate**: progressive Sparse→Speex hybrid AEC runs in normal Lily immediately with no
  feature flag (item 64); `bargeIn` defaults on for fresh and missing settings, and an explicit saved
  `false` is honored. Turn it off for half-duplex if Lily still interrupts herself on some hardware.
  A headset's hardware mute switch is invisible to the backend — while muted there is no echo and no
  near-end speech. P3/P6 owner-hardware verification is still pending before hardware acceptance
  (combined hybrid only; Sparse-only trials do not verify it); no automatic microphone opening. Noise
  suppression affects the Speex path only and not Sparse until handoff, potentially indefinitely;
  post-handoff mechanics belong to
  [echo-cancellation.md](../architecture/echo-cancellation.md#progressive-hybrid-cancellation-current).
- **Echo-dominance gate**: [ADR-0019 echo-dominance gate](../decisions/0019-echo-dominance-gate.md)
  is Shadow-only developer instrumentation (off by default, no muting, no user-visible control).
  Hybrid evidence is unsupported/zero, so the gate stays off; P3/P6 owner-hardware verification is
  pending before hardware acceptance, `EchoGateEnforce` stays rejected, and valid mixed evidence
  remains open. Calibration/tuning limits:
  [echo-cancellation.md](../architecture/echo-cancellation.md#known-limitations).
- **Non-blocking stream**: deltas render incrementally; voice status sits in the composer control
  row (Chat) or panel (Settings).
- **Future**: wake-word, streaming STT, a TTS voice picker when a provider exposes voices, Russian
  localization (item 47). No extra voice screens: controls live in the chat composer and Settings.
  Message queue (items 42/59) old per-conversation design is obsolete; a future single-dialogue
  queue is deferred without a timeline, so the current no-queue behavior stays and no queue strip
  is shown.
- `Stop playback` is scoped to spoken replies of the current turn; a new accepted turn retires any
  residual playback before speaking. The mock exposes automatic capture levels, permission
  enforcement and `lily.voice.mockStopPlaybackError=1`.

## Verification and pending gates

- Frontend rules rely on `frontend/src/features/voice/**` and the voice/chat/profile stores;
  `node:test` covers the pure voice, profile-switch, selector, coordination, settings and
  `uiFailure` suites (including the `voice.stopPlayback` copy). Component and DOM-level voice UI
  behaviour is verified by review and mock browser checks until component tests exist
  ([testing.md](../standards/testing.md)).
- Backend capability/stop/level behaviour is covered by `internal/voice/**` tests,
  `internal/bootstrap/app_voice_reconcile_test.go` and
  [ADR-0026](../decisions/0026-voice-capabilities-playback-suppression-and-metering.md). Speech
  eligibility and live voice activity are covered by the voice speech-policy and live-activity tests,
  `internal/conversation/app/speech_signals_test.go` and fake voice end-to-end
  `internal/bootstrap/speech_flow_e2e_test.go`
  ([ADR-0027](../decisions/0027-reply-activity-and-provider-independent-tts.md)); real providers,
  audio hardware, the native desktop shell and a live/user database remain unverified.
- Voice timing, hardware and measurement verification:
  [testing-voice.md](../standards/testing-voice.md); the P3/P6 owner-hardware verification above
  (combined hybrid) is the remaining UX-relevant verification.

## References

- [ADR-0007 barge-in arbiter](../decisions/0007-barge-in-arbiter.md),
  [ADR-0013 echo cancellation](../decisions/0013-echo-cancellation.md),
  [ADR-0015 audio devices and mic monitor](../decisions/0015-audio-devices-and-mic-monitor.md),
  [ADR-0018 TTS phrase length limit](../decisions/0018-tts-phrase-limit.md),
  [ADR-0019 echo-dominance gate](../decisions/0019-echo-dominance-gate.md),
  [ADR-0026 independent voice capabilities, playback suppression and conversational
  metering](../decisions/0026-voice-capabilities-playback-suppression-and-metering.md),
  [ADR-0027 reply activity and provider-independent TTS](../decisions/0027-reply-activity-and-provider-independent-tts.md),
  [ADR-0028 one Lily dialogue](../decisions/0028-one-lily-one-history.md)
- [audio-pipeline.md](../architecture/audio-pipeline.md) — voice lifecycle and playback;
  [barge-in.md](../architecture/barge-in.md);
  [echo-cancellation.md](../architecture/echo-cancellation.md) —
  [Known limitations](../architecture/echo-cancellation.md#known-limitations)
- [settings.md](settings.md) ([Advanced tab](settings.md#advanced-tab), [Voice tab](settings.md#voice-tab));
  [chat.md](chat.md); [ui-ux.md](ui-ux.md);
  [frontend-state.md](../standards/frontend-state.md#errors-and-diagnostics)
- [product-decisions.md](../product-decisions.md) — items 45, 48–50, 54–55, 58, 61, 63–64
