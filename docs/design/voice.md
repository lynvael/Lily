# Voice Experience

Status: Current
Scope: microphone, playback and interruption experience — mic enable/disable semantics, the chat voice
state indicator, barge-in feedback, echo/noise suppression controls as the user meets them, TTS phrase
limit experience and pending hardware gates. Control-level detail is in [settings.md](settings.md);
shared UX in [ui-ux.md](ui-ux.md).

## Microphone control

- **Single activation point**: one microphone on/off button in the composer (`MicButton`, labels "Turn
  microphone on"/"Turn microphone off", `aria-pressed`); it calls `VoiceService.SetMicIntent(sequence,
  conversationID)` through `voiceStore`. The intent carries the open conversation id for on (it must
  exist: new conversations come from the model's `create_conversation` app tool — on a committed
  exchange move `conversation.created` selects the destination and moves the mic target with it —
  or the UI "Create conversation" action) and an empty id for off.
- The button treats `micDesired || micEnabled` as on, so Off stays reachable while capture is still
  opening; a pending disable keeps it disabled (`busy`) until ack or error.
- Disabled when the mic is off and no conversation is active, with title "Select or create a
  conversation first". While voice is unavailable the button is disabled with title "Voice is
  unavailable in this build"; when the status request failed it shows "Voice is unavailable"
  instead. The button never puts the raw backend error text in its title; errors appear in
  `VoiceIndicator`.
- VAD segmentation happens in Go. The UI stays on the chat screen: voice turns are ordinary messages in
  that conversation, `reply.*` events stream the answer, and `voice.transcript {conversationId, text}`
  reports the recognized text (shown as an optimistic user message, reconciled on the terminal event —
  see [chat.md](chat.md)).
- The mic button stays usable while a reply streams.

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
  `micEnabled`/`conversationId` and surfaces the error in the indicator.
- When a voice turn's `create_conversation` moves the exchange, the reply keeps playing in the new
  conversation, the mic/session target follows it, and the new conversation is selected in the
  sidebar; a newer explicit navigation is preserved, and an origin left empty disappears without
  turning the mic off.

## Voice state indicator

- `VoiceIndicator` in the chat header shows `listening → capturing → transcribing → arbitrating →
  thinking → speaking`, fed only by `voice.state` events `{state, sessionId, conversationId,
  micEnabled, error?}` from Go; no UI timers or guesses.
- Labels: "Listening…", "Capturing speech…", "Transcribing…", "Deciding how to respond…", "Thinking…",
  "Speaking…"; "Mic on"/"Mic off" are shown independently of the turn state.
- It renders nothing while idle with the mic off and no error/interruption; `role="status"
  aria-live="polite"`.
- Runtime vs status errors are separate: a failed `GetVoiceStatus` stores `statusError` and the
  indicator renders `ErrorNotice` (`voice.status`, explanation + action, optional `Details`,
  `Retry` calling `loadStatus`, `Retrying…` while loading) — the only voice error with `Retry`.
  Voice errors reported by `voice.state` or a mic-intent call live in `voiceStore.error` and render
  `ErrorNotice` (`voice.runtime`, explanation + optional `Details`, dismiss `X` only, no `Retry`).
  Both default to `role="alert"`.
- Planned (item 58, not implemented): this indicator moves out of the chat header into the composer
  voice panel ([Planned voice panel placement](#planned-voice-panel-placement)); the chat header
  then carries no voice elements.

## Barge-in and interruption

- **Switch**: Settings → Advanced → Interruptions "Voice barge-in (hands-free)" (`bargeIn`, default off
  until the manual hardware smoke gate passes) — [settings.md](settings.md#advanced-tab). Off is the
  half-duplex fallback: speech during Lily's reply is ignored. No new interruption preference exists;
  the Decision model and decision/retort prompts sit beside the switch, and with barge-in on and no
  Decision model selected Lily stops speaking and treats what you say as a new message. Planned
  (item 55, not implemented): the default is barge-in on (interrupting Lily counts as a new message);
  `bargeIn` stays default `false` until the echo-cancellation fix (in progress) and the P6 hardware
  verification pass (see Limitations and pending gates).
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
  immediately. Decision rules, arbiter fallback and batching belong to
  [barge-in.md](../architecture/barge-in.md).
- **Feedback**: `voice.interruption {sessionId, conversationId, decision, transcript}` (legacy
  `emotion`/`style`/`retort` fields removed; a Go contract test pins the payload fields). The indicator
  shows "Barge-in: Lily stopped/continued/retorted" with the transcript in the title; `arbitrating` is
  shown as "Deciding how to respond…" while the decision model runs.

## Devices, monitor and playback

- Settings → Audio holds the microphone/speaker selects, microphone level meter and output volume
  ([settings.md](settings.md#audio-tab)). Device IDs are opaque OS strings and may change when hardware
  is re-enumerated; a saved ID for an unplugged device stays selected as "Unavailable device — select
  another".
- Capture never falls back to another microphone; the failure is shown. Playback retries once with the
  system default device when the selected output is invalid/unavailable.
- The selected input applies from the next time the mic is turned on; the selected output from the next
  voice reply (a reply already playing is not interrupted). Output volume applies immediately.
- The microphone level meter follows `voice.micLevel` (normalized 0..1, ~10 Hz) while the Audio tab is
  open. The monitor taps the active capture stream when the mic is on and otherwise opens its own
  capture stream on the selected input for the duration of the tab, so an OS microphone-in-use indicator
  may appear; the meter is best-effort and not replayed after reconnect.
- Audio errors stay local to the Audio card: device-list failure `ErrorNotice` (`audio.devices`,
  `Retry` reloads devices only), monitor start / `voice.micLevel {level, error?}` failure
  `ErrorNotice` (`audio.monitor`, `Retry` only while audio is usable), live volume `SetVoiceVolume`
  failure `ErrorNotice` (`audio.volume`, `Retry` repeats the live call with the current value; stale
  attempts ignored). A capture `Read` error on the live mic turns the mic off and reports
  `microphone is unavailable: <cause>` in `voice.state` (`voice.runtime`, dismissible in the
  indicator, no `Retry`).
- Playback requests 48 kHz stereo as the desired format; the adapter reports the negotiated
  `PlaybackStream.Info()` and the pipeline converts clips to it, so the device format is not assumed.

## TTS phrase length

- Settings → Voice has the "Phrase length limit" slider (20–1000 runes, step 10, default 120) with a
  live `<N> characters` readout ([settings.md](settings.md)). The soft limit makes Lily wait until at
  least that many characters of a reply are buffered, then speak up to the next sentence boundary.
- Applies from the next voice reply; an in-flight reply keeps its current splitter. Streaming TTS is the
  backend; there is no other visible feedback.

## Errors

- Missing active STT/TTS profile, TTS/synthesis failure (`SpeakingFailed` from `speaking`),
  transcription failure or a failed `SetMicIntent` call are reported by Go in `voice.state`; the UI
  shows an `ErrorNotice` (`voice.runtime`: explanation + action, `Details` with the bounded original
  diagnostic when present, dismiss `X`, no `Retry`) and the session returns to `listening` (or
  `idle` if mic off). The mic button title carries only the availability reason (see Microphone
  control). A failed `GetVoiceStatus` is separate (`voice.status`) and has `Retry`. Audio device,
  monitor and live-volume errors stay local to the Audio card with their own `Retry` rules.
- Provider and empty-LLM-reply failures are reported once through `reply.failed` in chat (the
  failed reply notice in [chat.md](chat.md#message-thread)), while the voice state transition is
  emitted without a duplicate `voice.state` error. A playback failure that aborts a reply before its
  stream terminal emits `reply.cancelled` so chat reconciles, and the playback error itself stays in
  `voice.state`.
- Item 61 wording policy applies: English explanation/action copy from the closed `UiFailure`
  operations, `Details` only for a real bounded original message string (plain text, untranslated),
  no guessed cause, no `Retry` when the fix is an action. `Stop` is a status, not an error.
- Mic off never cancels the current reply. The stream is never blocked by voice: deltas render
  incrementally, status is a separate indicator, the chat stays scrollable.
- **Voice unavailable** (`!cgo` stub — builds are CGO-only): `GetVoiceStatus().available=false`,
  `GetAudioDevices()` reports unavailable with empty lists, `StartMicMonitor` returns an error, a
  microphone-on `SetMicIntent` returns an error, empty-id Off is accepted. The UI hides/disables local
  voice controls from backend status, not a frontend build flag: `MicButton` disabled with the
  unavailable title; `VoiceIndicator` hidden unless the status request failed (then alert + "Retry");
  the Audio tab shows the unavailable note and disables its controls.

## Voice states

| State | UI |
|---|---|
| mic off and idle (voice available) | `VoiceIndicator` hidden; `MicButton` outline |
| mic on, listening/capturing/transcribing | `MicButton` active (`aria-pressed`, primary ring); indicator shows the state label and "Mic on"/"Mic off" |
| thinking / speaking (mic off) | indicator keeps showing the reply; mic off never cancels it; playback continues |
| speaking with barge-in (`bargeIn=true`) | capture stays active; "Deciding how to respond…" while `arbitrating`; inline "Barge-in: Lily stopped/continued/retorted" |
| mic intent pending | button shows effective on (`micDesired || micEnabled`); Off stays reachable while capture opens; a pending disable stays disabled; `false` ack/error reconciles desired to actual |
| voice unavailable | mic button disabled, title "Voice is unavailable in this build" (or "Voice is unavailable" after a failed status request); status failure → `ErrorNotice` alert + "Retry" |
| voice error | dismissible `ErrorNotice` (`voice.runtime`) in the indicator, `role="alert"`, no "Retry"; state returns from Go; capture-error `voice.state` with `micEnabled=false` clears desired on |

## Planned voice panel placement

Accepted, not implemented (Luno's design decision, item 58, 2026-12-27). Current behavior above
still renders `VoiceIndicator` and `MicButton` in the chat header and composer.

- **One compact voice panel at the composer, owned by the main window** — not by `ChatScreen`; the
  chat header carries no voice elements.
- **Chat layout**: the panel sits directly above the message composer, outside the scroll area.
  Left: mic toggle button (40×40) with its actual state and a small unobtrusive live input-level
  mini-meter. Centre: voice cycle state with a distinct icon and short label (`Listening…`,
  `Capturing speech…`, `Transcribing…`, `Thinking…`, `Speaking…`, `Deciding how to respond…`),
  with the interruption outcome (`Lily stopped/continued/retorted`) as a secondary line only when
  it happened. Right: `Stop playback`, shown while there is speech to stop. Below the panel: voice
  errors in full text with close, `role="alert"`, the explanation visible immediately and technical
  details expandable (`Details`, item 61), and `Retry` for a failed status request (no truncation,
  no toasts or modals).
- **Independent states**: mic on/off and Lily speaking are independent; mic off does not stop
  Lily's speech. `Stop playback` (item 50) immediately stops TTS of the current reply without
  cancelling generation or disabling the mic; the header `Stop` stays the generation stop.
- **Connecting**: `Connecting microphone…` on a neutral button, cancellable; active accent and
  `Mic on` only after capture is confirmed; `Mic off` is not shown before disable is confirmed.
- **Level meter** (item 49): a calm real input-signal mini-bar, non-clickable, no decorative
  animation, not announced by screen readers.
- **Settings**: while a voice session is active, connecting, or needs attention, the same panel
  stays at the bottom of the main area; when the mic is off and no session is active, the Settings
  panel is hidden. Chat then shows only the neutral mic button at the composer.
- **Settings toggles** (items 48, 54): Settings → Voice has two independent persistent toggles,
  `Microphone` (voice input; disabling removes the mic button and level meter) and `Lily's voice`
  (TTS playback; disabling keeps voice input working); both disabled = plain text UI; both enabled
  by default. The Chat mic button controls the current capture session, not the global permission;
  technical unavailability is distinguished from user disable (reason shown at the disabled
  control). Enabling the mic for a conversation stays available only in Chat; Settings can stop an
  already active capture session. Journal gets no voice controls.
- **Rejected alternatives**: header chip (competes with title/typing/stop/stats, far from the
  mic); mic-button-only indicator (cannot explain transcribe/speak with the mic off); Chat-only
  panel (hides active capture in Settings); permanent global sidebar indicator (detaches the
  control from input, depends on future sidebar collapse).
- **Implementation split** (left to implementers): backend — reliable capture start/end events,
  playback-stop capability, conversational level source; frontend — shared panel layout, width
  adaptation, meter smoothing, focus and accessibility.
- Does not change the P6 gate for `bargeIn` (item 55).

## Planned voice UX (accepted, not implemented)

- **Voice panel, voice-disable toggles, `Stop playback` and the input-level mini-meter** (items
  48–50, 54): see [Planned voice panel placement](#planned-voice-panel-placement).
- **Default barge-in on** (item 55; item 45's default interruption behavior): interrupting Lily
  counts as a new message. `bargeIn` stays default `false` until the echo-cancellation fix and P6
  hardware verification. The arbiter and interruption controls already live in the Advanced settings
  group (item 45, [settings.md](settings.md#advanced-tab)); no new interruption preference exists.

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
- **Non-blocking stream**: deltas render incrementally; voice status is a separate indicator.
- **Future**: wake-word, streaming STT, a TTS voice picker when a provider exposes voices. No extra
  voice screens: controls live in chat and Settings.

## Verification and pending gates

- Rules rely on `frontend/src/features/voice/**`, `stores/voiceStore.ts` and
  `stores/chatVoiceCoordinator.ts` (the last covered by `node:test`; `lib/uiFailure.ts` covers the
  `voice.status`/`voice.runtime`/`audio.*` copy and diagnostic rules); component and voice UI tests
  are pending ([testing.md](../standards/testing.md)).
- Voice timing, hardware and measurement verification follow [testing-voice.md](../standards/testing-voice.md);
  the manual hardware smoke gate above is the remaining UX-relevant gate.

## References

- [ADR-0007 barge-in arbiter](../decisions/0007-barge-in-arbiter.md),
  [ADR-0013 echo cancellation](../decisions/0013-echo-cancellation.md),
  [ADR-0015 audio devices and mic monitor](../decisions/0015-audio-devices-and-mic-monitor.md),
  [ADR-0018 TTS phrase length limit](../decisions/0018-tts-phrase-limit.md),
  [ADR-0019 echo-dominance gate](../decisions/0019-echo-dominance-gate.md),
  [ADR-0023 move the active exchange](../decisions/0023-move-exchange-on-create-conversation.md)
- [audio-pipeline.md](../architecture/audio-pipeline.md) — voice lifecycle and playback;
  [barge-in.md](../architecture/barge-in.md);
  [echo-cancellation.md](../architecture/echo-cancellation.md) —
  [Known limitations](../architecture/echo-cancellation.md#known-limitations)
- [settings.md](settings.md) ([Advanced tab](settings.md#advanced-tab)); [chat.md](chat.md);
  [ui-ux.md](ui-ux.md); [frontend-state.md](../standards/frontend-state.md#errors-and-diagnostics)
- [product-decisions.md](../product-decisions.md) — items 45, 48–50, 54–55, 58, 61
