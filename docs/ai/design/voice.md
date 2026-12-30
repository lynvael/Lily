# Voice Experience

Status: Current
Scope: microphone, playback and interruption experience — mic semantics, continuous dictation
preview/countdown/recovery, inline voice controls in Chat and Settings, voice capabilities,
barge-in feedback, playback ducking, stop playback, spoken-reply selection, live voice reply
activity, level meters, suppression controls as seen by the user, TTS phrase limit and pending
hardware gates. Control detail: [settings.md](settings.md); shared UX:
[ui-ux.md](ui-ux.md); backend contracts:
[voice-contracts.md](../architecture/voice-contracts.md),
[audio-pipeline.md](../architecture/audio-pipeline.md). Continuous voice draft:
[ADR-0039](../decisions/0039-continuous-voice-draft.md).

## Voice panel

The voice surface is owned by the main window, not by the Chat or Settings screens; one
`VoicePanel` instance is passed to both.

- **Chat**: inline in the composer control row below the input card, left of the context
  indicator, global LLM profile selector and transient "Applying profile…" hint. Full-width voice
  errors wrap below the row; the chat header carries no voice elements; there is no separate
  panel above the composer. Settings uses the bottom panel slot above the save footer, outside
  scrolling content, also in loading and settings-load error branches; keeps its panel layout,
  `Mic on`/`Mic off` toggle, solid-bar meter and visibility rules.
- **Idle, permitted, mic off**: pill with mic icon and visible `Dictate`, accessible name
  `Dictate — turn microphone on`; clicking turns the mic on. Disabled states carry a reason in
  the title and `aria-describedby`: "Loading voice status…"; "Voice is unavailable in this
  build" or "Voice is unavailable" after a failed status request; "Applying the selected LLM
  profile…" during a profile switch. There is no conversation prerequisite. With the global
  Microphone capability off the pill and meter are hidden; both capabilities off and settled
  gives a plain text composer (`Stop playback` and pending status/errors still surface). User
  disable and technical unavailability stay distinct.
- **Confirmed mic on**: destructive/recording-styled pill with mic icon and visible `Stop`,
  readable in light and dark, accessible name `Stop — turn microphone off`; clicking turns the
  mic off. The Chat mic is an action button without `aria-pressed` (the Settings mic stays a
  toggle with `aria-pressed`). A destructive dot and horizontal dashed level meter show in Chat
  only while the microphone capability is on, the mic is confirmed on and the control expanded:
  destructive-tinted track with a lit prefix proportional to level, following `voice.micLevel` at
  ~10 Hz, static gradients, `aria-hidden`, non-interactive, not announced.
- **Transition states**: connecting is a neutral cancellable icon-only loader pill whose
  accessible name and title identify cancellation, with a connecting status; a pending disable
  shows a neutral disabled loader pill without Dictate/Mic off, using that status as its
  accessible name and title; stopping a confirmed mic keeps the destructive `Stop` pill
  `aria-disabled` showing "Stopping…" and never flips to `Dictate` before acknowledgement.
- **Active states**: compact icon plus the visible cycle label (`Listening…`, `Capturing
  speech…`, `Transcribing…`, `Deciding how to respond…`, `Thinking…`, `Speaking…`) in one
  `role="status"` `aria-live="polite"` region. The secondary line `Barge-in: Lily stopped` /
  `Lily continued` / `Lily retorted` / `Lily stayed silent` appears only when one happened
  (transcript in title). `Stop playback` appears only while `playbackMessageId` is set. Playback,
  status and errors work while the microphone capability is off; one status region, no duplicate
  announcements.
- **Dictation countdown**: beside the dictation control in Chat and in the expanded Settings
  panel, a `role="timer"` `aria-live="off"` indicator shows the Go-authoritative countdown while
  a draft is capturing with auto-send armed (remaining seconds to one decimal with the accessible
  label `Auto-send in N seconds`, plus a thin progress bar from the draft's frozen send pause);
  it hides when idle, recoverable or not counting. While `transcribing`, it shows
  `Waiting for transcription…` when `pendingFragments > 0` and `Deciding how to respond…` when
  `pendingFragments === 0`, matching the composer preview. The value comes only from
  `voice.draft`, never a UI timer or settings rescale.
- **Settings**: visible only while a voice session is active, connecting or needs attention;
  hidden when the mic is off and no session is active; 40×40 mic toggle with actual `Mic on`/`Mic
  off` and solid-bar meter; cannot enable new capture. Journal has no voice controls. In Settings
  the connecting status is concrete, the mic control sends an Off intent with a higher sequence
  while an open is pending, and accent/`Mic on` appear only after capture is confirmed; while
  stopping it keeps `Mic on` with
  "· Stopping…" and disables repeat clicks; when the mic is off while Lily thinks/speaks it is
  static `Mic off`. Mic state is independent of the turn cycle.
- **Focus**: voice controls never steal focus. If `Stop playback` disappears and focus fell to
  `body`, focus moves to the mic pill (when not disabled), then the voice root, then the chat
  composer / settings content.
- **Layout**: Chat control row and Settings panel wrap on narrow widths without overflow or
  clipped labels/errors. There is no Chat compact mode or threshold; Settings keeps its
  compact/wrap rules.

## Microphone control

- **Single activation point**: the mic control sends `SetMicIntent(sequence, enabled)`. Chat
  presents an action pill (`Dictate — turn microphone on` / `Stop — turn microphone off`, no
  `aria-pressed`); Settings presents a toggle (`Mic on`/`Mic off`, "Turn microphone on"/"Turn
  microphone off", `aria-pressed`). The intent is target-free (no conversation id) for the one
  dialogue. The control treats `micDesired || micEnabled` as on, so Off stays reachable while
  capture opens; a pending disable stays disabled until ack or error.
- While a global profile switch is pending, Chat blocks starting capture (`Dictate` disabled
  with the profile reason); active capture/Stop stays usable and an already-running capture can
  still read the old backend profile at turn start (accepted race). The control never shows raw
  backend error text in its title; errors appear in voice notices.
- When the global Microphone capability is off, mic intents fail closed in the backend and the
  Audio-tab monitor is disabled. VAD segmentation happens in Go; the UI stays on chat: voice
  turns are ordinary messages, `reply.*` stream the answer, and `voice.transcript` reports
  recognized text in voice status; canonical chat messages appear through history reconciliation
  on `reply.started` and terminal events (a late transcript never adds a message)
  ([chat.md](chat.md)). When `available=false` (capture pipeline unavailable), mic and device
  controls are disabled, but text replies can still speak if TTS and audio output are wired. The
  mic control stays usable while a reply streams (a new turn is rejected, no queue).

## Mic on/off semantics

- Mic off (the Chat `Stop` pill) means "stop capture and do not auto-send". It closes capture
  and makes barge-in impossible, but does **not** cancel Lily's current reply, playback or TTS
  and does **not** end the voice session; the answer keeps playing and the state moves to `idle`
  only after it finishes. An active voice draft immediately loses automatic submission: accepted
  fragments drain and the available text is retained as a recoverable preview for manual editing
  and sending, never auto-sent; an empty draft clears. Mic on makes capture/VAD active, including
  during `thinking`/`speaking` when barge-in is enabled.
- Capture belongs to the one dialogue; there is no conversation selection or target guard.
  `voice.state` drives actual state; a superseded/false intent reconciles desired state; a voice
  turn is accepted only when no reply is active; the shared reader routes every reply to voice by
  admission sequence/origin
  ([frontend-state.md](../standards/frontend-state.md#voice-store-guards)).
- A `false` ack or error reconciles logical desired state to actual `micEnabled` and surfaces the
  error in the panel. A superseded intent is not an error; a newer state event or capture failure
  wins over an older ack; auto-disable clears desired even with an empty error unless a newer
  enable is pending.
- **TTS independence**: `Lily's voice` speaks replies from typed text and voice alike whenever
  enabled, independent of microphone state and one-dialogue admission. Turning the mic off never
  suppresses text-reply synthesis; an accepted typed send after a terminal reply retires any
  residual playback of that reply as an interruption before the new turn speaks
  ([audio-pipeline.md](../architecture/audio-pipeline.md#cancellation-errors-backpressure)).
  There is no conversation move or target switch: voice turns, mic and playback belong to the
  one dialogue ([ADR-0028](../decisions/0028-one-lily-one-history.md)).

## Voice states and interruption feedback

- The Chat status region (and Settings panel center) shows `listening → capturing → transcribing →
  arbitrating → thinking → speaking`, fed only by `voice.state` from Go; no UI timers. The
  continuous draft preview and countdown are fed independently by `VoiceDraft` (they do not infer
  readiness from `voice.state`). Chat shows the mic action independently of the cycle; Settings
  shows `Mic on`/`Mic off` independently. One `role="status"` `aria-live="polite"` region carries
  cycle, interruption line and status; no duplicate announcements.
- Interruption feedback: the secondary line `Barge-in: Lily stopped/continued/retorted/stayed
  silent` (transcript in title) shows only after an interruption and clears on idle, listening, a
  new capture or a fresh idle/listening state;
  arbitration shows "Deciding how to respond…". `voice.interruption` carries `{sessionId,
  decision, transcript}` (no conversation ID; legacy `emotion`/`style`/`retort` removed; a Go
  contract test pins payload fields). A `silence` event is emitted only after the saved user
  messages commit and triggers a newest-history reconcile so the committed user messages appear
  without a reply ([frontend-state.md](../standards/frontend-state.md#wails-event-synchronization)).
- **Read-only draft preview and recovery**: the composer shows a `Voice draft (read-only)` group
  separate from the typed textarea with the Go-owned combined text (or `Listening…`, `Waiting for
  transcription…`, `Deciding how to respond…`), status labels (`Read-only`, and `Not sent
  automatically` plus the generic error label when recoverable), and a Dismiss action only once
  recoverable pending fragments reach zero. The UI never edits draft text in place, mixes it into
  a voice send or auto-sends it. When a recoverable draft has no pending fragments, its text is
  merged once into the typed composer without losing existing typed text (empty becomes the text;
  existing text is preserved and separated) and the Go draft is dismissed; repeated snapshots or
  remounts retry only dismissal without duplicating text. Stop recovery without an error needs no
  notice; a dictation error also shows a dismissible status notice `Dictation stopped: <label>.
  Recovered text was added to your message for manual sending.` Go keeps a recoverable draft
  until the UI dismisses it, and new speech is ignored (not deferred or queued) while it exists.
  Details:
  [chat.md](chat.md#composer).
- **Spoken reply selection**: speech eligibility follows reply structure
  ([audio-pipeline.md](../architecture/audio-pipeline.md#speech-eligibility-and-live-voice-activity),
  [ADR-0027](../decisions/0027-reply-activity-and-provider-independent-tts.md)). The first
  technical round can be heard while arriving and its buffered tail flushes at a tool-call
  boundary without interrupting playback; later-round text shows in chat but is not spoken live,
  and only confirmed final text of a successfully completed reply is spoken once after
  completion. First-round-equals-final is spoken once; a successful action-only reply adds no
  speech and is not an error; failed/cancelled replies speak no final text; a truly empty reply
  still fails. Voice replies show the same live reply activity summary and entries as text
  (arriving live); copy, entries and accessibility belong to
  [chat.md](chat.md#reply-activity). Barge-in fallback, stop-playback and Lily-voice suppression
  keep their semantics.

## Stop playback

- `Stop playback` appears only when status reports a `playbackMessageId`: inline in the Chat
  control row or on the right of the expanded Settings panel. It calls
  `VoiceService.StopPlayback(messageID)`.
- It stops Lily's speech for that assistant message immediately without cancelling LLM
  generation, disabling the microphone or emitting `reply.cancelled`: the reply keeps streaming
  and persists, and the session moves to `Thinking…` until the reply finishes (then
  `Listening…`/`idle`). The header Stop remains the generation stop. A failed stop shows the
  dismiss-only `voice.stopPlayback` error below the voice controls.
- `Lily's voice` off uses the same speech-stop path: the current spoken reply is silenced and
  later replies are silent (voice input keeps working); generation and chat replies still
  complete. Re-enabling does not voice an already-silent reply.

## Barge-in and interruption

- **Switch**: Settings → Advanced → Interruptions "Voice barge-in (hands-free)" (`bargeIn`,
  default on for fresh and legacy-missing settings; explicit saved `false` honored) —
  [settings.md](settings.md#advanced-tab). Off is the half-duplex fallback: speech during any
  active reply (including `Thinking…` before playback and `Speaking…`) is ignored. Turning it off
  mid-interruption cancels the pending decision, restores playback volume, keeps the reply
  running and recovers the accepted input as a not-auto-sent draft; ordinary dictation without an
  active reply is unaffected. No new interruption preference exists; the Decision model and
  decision/retort prompts sit beside the switch, and with barge-in on and no Decision model
  selected Lily stops speaking and treats what you say as a new message. Default barge-in on is
  item 55, implemented for single-user preproduction by item 64 (see Limitations and pending
  gates).
- **When on**: you can speak while Lily is thinking or speaking, with speakers or headphones;
  Lily's own voice is removed from the microphone. Speech onset immediately ducks the active
  playback stream to 25% of your volume without changing your saved volume; playback restores on
  continue, no speech, failure, decision or stop/toggle off. Echo cancellation is always on with
  the microphone (no off switch); mechanics, tuning and echo limits:
  [barge-in.md](../architecture/barge-in.md),
  [echo-cancellation.md](../architecture/echo-cancellation.md)
  ([ADR-0013 echo cancellation](../decisions/0013-echo-cancellation.md)). Noise suppression
  controls: [settings.md](settings.md#voice-tab). Speech starts, including barge-in, also pass
  the microphone sensitivity threshold set in Settings → Audio
  ([settings.md](settings.md#audio-tab), [ADR-0038](../decisions/0038-manual-microphone-sensitivity.md)).
  Dictation pauses in Settings → Audio set how long silence ends a fragment and permits sending
  the combined draft ([settings.md](settings.md#audio-tab)).
- **What you see**: a draft spoken during an active reply either stops Lily and is answered, lets
  the current reply finish and answers afterwards, receives an in-character retort, or stops Lily
  and is kept without a new reply (yield / continue / retort / silence). The built-in decision
  prompt reserves silence for an explicit request to stop talking: pending queued drafts and the
  current combined draft are saved as user messages with no reply or TTS, and the UI shows
  `Lily stayed silent`. No arbiter profile is selected by default; without one a ready draft
  during an active reply yields immediately. A stopped/suppressed reply
  never returns to a false `Speaking…` state during barge-in. Decision rules, arbiter fallback
  and batching: [barge-in.md](../architecture/barge-in.md).

## Level meter and settings capabilities

- **Voice controls card** (Settings → Voice): two independent persistent switches, Microphone
  (off removes the microphone button and input level meter) and Lily's voice (off keeps voice
  input working), both enabled by default ([settings.md](settings.md#voice-tab)). Both off gives
  a plain text UI.
- **Chat recording indicator**: destructive dot and dashed meter in the composer control row
  (`aria-hidden`, non-clickable, static gradients, no pulse, not announced), shown only during
  confirmed capture with the Microphone capability on. Settings keeps the calm solid-bar
  mini-meter in the expanded panel under the same condition. Both follow the normalized
  `voice.micLevel` level (0..1, ~10 Hz) and are not replayed after reconnect. Backend capture
  publishes the level automatically without starting the Audio-tab monitor. The Audio-tab
  sensitivity input meter instead uses the final-input dBFS and labels raw input; meters
  subscribe through the shared ref-counted hook, not at app level or by the whole panel.
- **Audio tab gating**: committed `microphoneEnabled` off suppresses the Audio-tab monitor and
  disables the microphone input select and meter with reason `Microphone is off in Settings →
  Voice.` (also the meter hint), while speaker/output selection and output volume stay usable. A
  permitted but unavailable backend keeps the technical unavailable copy.

## Devices, monitor and playback

- Settings → Audio holds microphone/speaker selects, microphone level meter, microphone
  sensitivity input meter and slider, and output volume
  ([settings.md](settings.md#audio-tab)). Device IDs are opaque OS strings and may change on
  re-enumeration; a saved ID for an unplugged device stays selected as "Unavailable device — select
  another".
- Capture never falls back to another microphone; the failure is shown. Playback retries once
  with the system default device when the selected output is invalid/unavailable. The selected
  input applies from the next time the mic is turned on; the selected output from the next voice
  reply (a playing reply is not interrupted). Output volume applies immediately.
- The Audio-tab microphone level test and sensitivity input meter follow `voice.micLevel` while
  the tab is open and the microphone capability is on. During active capture the backend feeds
  them from that capture stream (the monitor only records device/tap intent; no second stream or
  ticker); the sensitivity input shows processed post-AEC input or a raw preview when AEC is
  bypassed or absent. Outside capture the monitor opens its own capture stream on the selected
  input for the duration of the tab and labels its input as a raw preview, so an OS
  microphone-in-use indicator may appear; meters are best-effort and not replayed after
  reconnect.
- Audio errors stay local to the Audio card: device-list failure `audio.devices` (Retry reloads
  devices only); monitor start / `voice.micLevel` error `audio.monitor` (Retry only while audio
  is usable); live volume failure `audio.volume` (Retry repeats the live call with the current
  value; stale attempts ignored). A capture `Read` error turns the mic off and reports
  `microphone is unavailable: <cause>` in `voice.state` (`voice.runtime`, dismissible below the
  voice controls, no Retry).
- Playback requests 48 kHz stereo as the desired format; the adapter reports the negotiated
  playback stream info and the pipeline converts clips to it, so the device format is not
  assumed.

## TTS phrase length

- Settings → Voice has the "Phrase length limit" slider (20–1000 runes, step 10, default 120)
  with a live character readout ([settings.md](settings.md)). The soft limit makes Lily wait
  until at least that many characters of a reply are buffered, then speak up to the next sentence
  boundary. Applies from the next voice reply; an in-flight reply keeps its current splitter.
  Streaming TTS is the backend; there is no other visible feedback.

## Errors

- Voice errors render below the voice controls (full-width below the composer control row in
  Chat; below the panel body in Settings) as full-width `ErrorNotice`s (`role="alert"`,
  explanation visible immediately, native `Details` only for a real bounded original diagnostic,
  no toasts or modals):
  - failed status request → `voice.status` with Retry (disabled/"Retrying…" while loading) — the
    only voice error with Retry;
  - `voice.state` runtime errors, mic-intent rejections and capture errors → `voice.runtime`,
    dismiss only, no Retry; Go reports state transitions;
  - failed stop playback → `voice.stopPlayback`: "Could not stop Lily's speech." / "Try again
    from the voice controls.", dismiss only.
  No duplicate live announcements; Audio-tab monitor errors stay in Audio.
- Missing active STT/TTS profile, synthesis failure, transcription failure or a failed
  `SetMicIntent` are reported by Go in `voice.state`; the session returns to `listening` (or
  `idle` if mic off). A transcription failure or fragment overflow also leaves the draft
  recoverable with its generic error label in the preview and notice. A failed status request is
  separate (`voice.status`) and has Retry.
- Provider and empty-LLM-reply failures are reported once through `reply.failed` in chat, while
  the voice state transition is emitted without a duplicate `voice.state` error. A playback
  failure that aborts a reply before its stream terminal emits `reply.cancelled` so chat
  reconciles; the playback error stays in `voice.state`. Stop playback and Lily-voice suppression
  never emit `reply.cancelled`. A failed silence save reports `failed to save message` via
  `voice.state` (`voice.runtime`, dismiss only, no Retry), returns to `listening`/`idle`, emits
  no `voice.interruption`, and is not retried automatically.
- Shared wording policy: item 61 ([ui-ux.md](ui-ux.md#errors-and-feedback)); Stop is a status,
  not an error. Mic off never cancels the current reply; the stream is never blocked by voice:
  deltas render incrementally, status sits in the composer control row (or Settings panel), the
  chat stays scrollable.
- **Voice unavailable** (`!cgo` stub — builds are CGO-only, or a VAD/ONNX/capture-pipeline
  failure): status reports unavailable, audio devices cannot be listed, monitor start and
  microphone-on intents error, Off is accepted. The UI hides/disables voice controls from backend
  status, not a frontend build flag: a disabled factual mic control with the unavailable reason
  (or the status error notice with Retry); the Audio tab shows the unavailable note and disables
  its controls. When only capture is unavailable (VAD init failed) but TTS and audio output are
  wired, typed replies still speak and Stop playback still works while capture/device controls
  stay disabled. User-disabled capabilities stay distinct: Microphone off removes the mic control
  and meter; Lily's voice off keeps voice input working.

## Limitations and pending gates

- **Hardware gate**: progressive Sparse→Speex hybrid AEC runs in normal Lily immediately with no
  feature flag (item 64); `bargeIn` defaults on for fresh and missing settings, and an explicit
  saved `false` is honored. Turn it off for half-duplex if Lily still interrupts herself on some
  hardware. A headset hardware mute switch is invisible to the backend — while muted there is no
  echo and no near-end speech. P3/P6 owner-hardware verification is still pending before hardware
  acceptance (combined hybrid only; Sparse-only trials do not verify it); no automatic microphone
  opening. Noise suppression affects the Speex path only and not Sparse until handoff, potentially
  indefinitely; post-handoff mechanics belong to
  [echo-cancellation.md](../architecture/echo-cancellation.md#progressive-hybrid-cancellation-current).
- **Echo-dominance gate**: removed by item 68;
  [ADR-0019 echo-dominance gate](../decisions/0019-echo-dominance-gate.md) is historical.
  Calibration/tuning limits:
  [echo-cancellation.md](../architecture/echo-cancellation.md#known-limitations).
- **Non-blocking stream**: deltas render incrementally; voice status sits in the composer control
  row (Chat) or panel (Settings).
- **Continuous dictation**: the Go-owned draft collects fragments while STT runs and waits for
  the frozen send pause plus outstanding STT before resolving; recoverable text is never
  auto-sent and waits for manual recovery/dismissal. Fragment and send pauses are configurable
  dictation preferences (defaults 200 ms and 2500 ms). Not a message queue.
- **Future**: wake-word, streaming STT, a TTS voice picker when a provider exposes voices, Russian
  localization (item 47). No extra voice screens: controls live in the chat composer and Settings.
  Message queue old per-conversation design (items 42/59) is obsolete; a future single-dialogue
  queue is deferred without a timeline, so the current no-queue behavior stays and no queue strip
  is shown.
- `Stop playback` is scoped to spoken replies of the current turn; a new accepted turn retires any
  residual playback before speaking. The mock exposes automatic capture levels, permission
  enforcement and a stop-playback failure flag
  ([frontend.md](../standards/frontend.md#backend-selection-and-mock-parity)).

## Verification and pending gates

- Pure voice, profile-switch, selector, coordination, settings and failure-copy logic is covered
  by the frontend Node suite; component and DOM-level voice UI behaviour is verified by review and
  mock browser checks until component tests exist ([testing.md](../standards/testing.md)).
- Backend capability, stop, level, speech eligibility, live voice activity, continuous draft
  preview/countdown, frozen deadlines, FIFO overflow, recovery/dismissal, ducking and barge-in
  silence batch saving/failure/supersession are covered by Go tests, fake voice end-to-end tests
  and frontend pure-module tests
  ([ADR-0026](../decisions/0026-voice-capabilities-playback-suppression-and-metering.md),
  [ADR-0027](../decisions/0027-reply-activity-and-provider-independent-tts.md),
  [ADR-0034](../decisions/0034-silence-barge-in-outcome.md),
  [ADR-0039](../decisions/0039-continuous-voice-draft.md)); real providers, audio hardware, the
  native desktop shell and a live/user database remain unverified.
- Voice timing, hardware and measurement verification:
  [testing-voice.md](../standards/testing-voice.md); the P3/P6 owner-hardware verification above
  (combined hybrid) is the remaining UX-relevant verification.

## References

- [ADR-0007 barge-in arbiter](../decisions/0007-barge-in-arbiter.md),
  [ADR-0013 echo cancellation](../decisions/0013-echo-cancellation.md),
  [ADR-0015 audio devices and mic monitor](../decisions/0015-audio-devices-and-mic-monitor.md),
  [ADR-0018 TTS phrase length limit](../decisions/0018-tts-phrase-limit.md),
  [ADR-0019 echo-dominance gate (historical, withdrawn)](../decisions/0019-echo-dominance-gate.md),
  [ADR-0026 independent voice capabilities, playback suppression and conversational
  metering](../decisions/0026-voice-capabilities-playback-suppression-and-metering.md),
  [ADR-0027 reply activity and provider-independent TTS](../decisions/0027-reply-activity-and-provider-independent-tts.md),
  [ADR-0028 one Lily dialogue](../decisions/0028-one-lily-one-history.md),
  [ADR-0034 silence as a barge-in outcome](../decisions/0034-silence-barge-in-outcome.md),
  [ADR-0038 manual microphone sensitivity](../decisions/0038-manual-microphone-sensitivity.md),
  [ADR-0039 continuous voice draft](../decisions/0039-continuous-voice-draft.md)
- [audio-pipeline.md](../architecture/audio-pipeline.md) — voice lifecycle and playback;
  [barge-in.md](../architecture/barge-in.md);
  [echo-cancellation.md](../architecture/echo-cancellation.md) —
  [Known limitations](../architecture/echo-cancellation.md#known-limitations)
- [settings.md](settings.md) ([Advanced tab](settings.md#advanced-tab), [Voice tab](settings.md#voice-tab));
  [chat.md](chat.md); [ui-ux.md](ui-ux.md);
  [frontend-state.md](../standards/frontend-state.md#errors-and-diagnostics)
- [product-decisions.md](../product-decisions.md) — items 45, 48–50, 54–55, 58, 61, 63–64, 68
