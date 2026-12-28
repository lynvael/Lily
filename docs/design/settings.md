# Settings

Status: Current
Scope: settings screen — tabbed layout, auto-save feedback, Model, Audio, Voice (incl. voice
controls), Advanced and Engine profiles tabs, the main-window voice panel slot, engine parameter
forms, profile edit dialog and write-only secrets. Validation/update semantics:
[settings-contracts.md](../architecture/settings-contracts.md); retry and concurrent-edit handling:
[frontend-state.md](../standards/frontend-state.md). Shared UX: [ui-ux.md](ui-ux.md); voice behaviour:
[voice.md](voice.md); Chat voice control and global profile selector: [chat.md](chat.md#composer).

## Layout and tabs

- Full-height flex column: scrollable area with a centered column (`max-w-4xl`, 896 px), the
  main-window voice panel (`bottomPanel` slot, [voice.md](voice.md#voice-panel)) above the sticky
  status footer, and that footer pinned below it on every tab. The voice panel is rendered outside
  the scrolling content and also in the settings loading and `settings.load` error branches (where
  it shows only active/connecting/attention-needed state or a status error). Header "Settings",
  subtitle "Changes are saved automatically and apply to the next message or voice turn.".
- `Tabs`: **Model**, **Audio**, **Voice**, **Advanced**, **Engine profiles** (default `model`). Voice
  and Advanced triggers show a small destructive dot (`TabErrorDot`, sr-only "(has validation errors)")
  while their fields are invalid. Model has no validation dot: its fields are the LLM profile,
  context window, preserve reasoning and system prompt, none of which carry local validation; the
  Max tokens quarter-window rule lives on Advanced but is surfaced on Model as a cue (below). An empty
  LLM profile is valid (fresh install shows no error state).
- Validation ownership: generation parameters and the custom arbiter prompts belong to Advanced;
  `ttsVoice` belongs to Voice; Max tokens' context-window limit belongs to Advanced and additionally
  appears as a Model cue linking to the field. Generation parameters and the Decision model moved
  from Model/Voice into Advanced (item 45, implemented).
- Settings edits auto-save 300 ms after the last change (no Save button), except the two voice
  capability switches, which flush immediately; profile create/edit/delete and secret set/clear
  are immediate calls with their own inline statuses. The composer global LLM profile selector
  (Chat) also uses the settings queue with an immediate flush through the same grouped
  `UpdateDefaultModel` write; Settings keeps its 300 ms debounce for its own edits. Model and
  Advanced edits build
  one default-model group (`llmProfileId`, `systemPrompt`, `params`) and send one grouped
  `UpdateDefaultModel` write with nullable per-field params; an edit on either tab serializes the
  complete latest group. The Engine profiles tab keeps its content mounted (`forceMount`, hidden when
  inactive) so in-progress create forms and secret inputs survive tab switches; editing a profile
  opens a controlled modal dialog instead (Engine profiles tab).
- Screen states: first load → centered spinner "Loading settings…"; load failure with no data →
  `ErrorNotice` (`settings.load`: explanation + action, native `Details` when a diagnostic exists,
  `Retry`) in a centered card.
- The conversation list is hidden in Settings, so the same single background-generation indicator
  as in the sidebar appears on the `Chat` nav item while any reply is generating (item 60,
  implemented: static incomplete-ring icon in the accent color, tooltip `Generating reply`,
  accessible description via `aria-describedby`, polite state-change announcement without
  navigation spam; [chat.md](chat.md#conversation-list)).
- Settings load and save/reload errors use the shared `ErrorNotice` wording policy (item 61): English
  explanation and action copy from the closed `UiFailure` operations, native `Details` only when a
  bounded original diagnostic exists, caller-owned `Retry`/`Dismiss`, and no duplicate live
  announcements. Field-level validation stays inline under its field. `Retry` repeats only the specific
  failed operation (settings refresh or the failed fields); no `Retry` when the fix is an action (bad
  key, missing profile, validation error). Engine profile surfaces follow the same policy: profile
  list load/reload errors use `profiles.load` with `Details` and a reload-only `Retry`; save errors use
  `profiles.save` with `Details` and no `Retry` button (the Save/Create action remains); delete/in-use
  errors use `profiles.delete` with `Details` and no `Retry` (confirmation stays visible); secret
  set/clear failures use local `ErrorNotice`s with `Details` and `Retry` only while the input/key
  still allows a meaningful repeat. Field/client validation stays inline.

## Auto-save and footer

- Footer (`role="status" aria-live="polite"`): status left; outline "Retry" right whenever a write failed
  or a reload after writes failed and no save is in progress (also after the error notice is dismissed).
- Failure state: a failed write or post-write reload renders an `ErrorNotice` with `role="none"` inside
  the footer's status region (operation `settings.save` or `settings.refresh`, explanation + action,
  native `Details` with the diagnostic, `Retry` calling `retrySave`, close `X` with label/title
  "Dismiss error" calling `dismissError`). Dismissing hides only the diagnostic text: the footer keeps a
  fallback "Not saved" / "Could not reload settings" and the outline "Retry" remains until a retry
  succeeds. Dismissing an error never implies success.
- Priority: saving/pending → spinner + "Saving…" (the failure notice is not shown while saving); failed
  write/reload → the `ErrorNotice` above, or the fallback once dismissed; any invalid field → "Fix
  invalid fields to save"; saved → check icon + "Saved"; else empty.
- Edits are debounced (`SETTINGS_SAVE_DEBOUNCE_MS` 300 ms), saved in serialized batches (latest value
  wins), and flushed when leaving the screen or on `beforeunload`. Invalid values are not sent. The form
  re-syncs from re-read `GetSettings()` after saves without overwriting edits made meanwhile. A failed
  save is retried together with the next edit; a failed reload is retried by "Retry" alone (no writes
  are re-sent).
- Voice capability switches (`microphoneEnabled`, `lilyVoiceEnabled`) flush immediately instead of
  waiting 300 ms; the composer global LLM profile selector also flushes its default-model write
  immediately through the same serialized queue without starting a Settings debounce. After a
  successful capability write the committed capability values are patched into the
  store even when the following `GetSettings()` refresh fails. A failed save remains visible and
  retryable in the footer. Immediate off gestures are intentional protection: turning `Microphone`
  off immediately calls `disableMic` when voice is available and capture is active, desired or
  pending; turning `Lily's voice` off immediately calls `stopPlayback(playbackMessageId)` when a
  playback id is present. They do not wait for persistence, so a failed save cannot leave capture
  or playback running ([voice.md](voice.md#stop-playback)).

## Model tab

Card "Default model", description "LLM profile, context window, system prompt and reasoning.".

The Model tab keeps only the LLM profile, context window, preserve reasoning and system prompt; the
Generation parameters moved to Advanced (item 45, implemented) and are saved together with the Model
fields in one grouped `UpdateDefaultModel` payload.

- **LLM profile**: `Select` ("LLM profile", placeholder "Select a profile"); options show
  `profile.model || profile.id` with endpoint as muted suffix; from the profiles snapshot; empty list →
  "No profiles configured — " + inline link button "open Engine profiles". A setup wizard for a
  missing LLM profile is deferred future work (item 53); the inline hint stays. While a composer
  global profile switch is pending, Model shows the effective pending profile and context-window
  validation uses it; prompt/param edits made during the pending switch carry the pending target.
  An explicit profile choice in Settings (including the previous committed or a third profile)
  takes precedence, stays visible, and saves as chosen without silent rewrite
  ([chat.md](chat.md#composer),
  [frontend-state.md](../standards/frontend-state.md#settings-draft-and-autosave)).
- **Small model** (planned, item 62, not implemented): one optional `Select` under the main LLM
  profile, default `Off`; options are existing `llm` profiles (including the main one if
  consciously chosen); a dedicated new profile type and silent use of the main model are rejected.
  Hint `Used to generate conversation titles. May incur additional usage costs.` Choosing another
  provider is visible (the first exchange content will be sent to it). Scope now: only conversation
  auto-titles; no other auxiliary tasks or separate selectors designed ahead. Title policy and
  implementation-left items: [small-model](../features/small-model.md).
- **Context window** (read-only): bordered muted box, label "Context window", hint "Set on the LLM
  profile (context_window); conversation history is trimmed to fit."; right side `${window} tokens` or,
  without a positive `params.context_window`, "Not set — conversation history is not trimmed", plus "Open
  Engine profiles" switching to that tab. Reads the selected profile's stored value (not engine
  capabilities). When Max tokens in Advanced violates the quarter-window rule, the box also shows the
  cue "Max tokens in Advanced: <error>." and a link button "Fix Max tokens in Advanced" that switches
  to Advanced, focuses the Max tokens input and scrolls it into view. This cue uses the same
  context-window validation (including the materialized default `2048` when Max tokens is empty) and
  does not add a Model error dot; the field error and dot stay on Advanced.
- **Preserve reasoning**: bordered `Switch` row, label "Preserve reasoning" (`htmlFor`), hint "Send saved
  reasoning back to the model in the conversation history. Applies from the next reply." linked with
  `aria-describedby`; default on; auto-saves via the 300 ms debounce (`updatePreserveThinking`); applies
  from the next reply (the current reply's own tool-loop round reasoning is always sent).
- **System prompt**: `Textarea` (4 rows), placeholder "Define how Lily should behave…".

## Audio tab

Single card `AudioSettingsSection`, title "Audio devices", description "Microphone and speaker
selection, input level test and output volume.". When voice status is loaded and not usable
(`available=false`, or the device probe reports `available=false`): muted line "Voice is unavailable in
this build; audio devices cannot be listed.", selectors and meter disabled, meter hint "Microphone test
is unavailable.". When the `Microphone` capability in Settings → Voice is off, the microphone input
select and meter are disabled with the reason `Microphone is off in Settings → Voice.` (also the
meter hint) and the monitor is suppressed; speaker selection and output volume stay usable. A
permitted but technical-unavailable backend keeps the unavailable copy instead.

- **Microphone (input)** and **Speaker (output)**: side-by-side `Select`s. First item "System default"
  (`""`); options are the device name with " (default)" for the default device. A saved ID not in the
  list adds "Unavailable device — select another" (or "Loading devices…" before the first load settles)
  so the saved value stays visible and switchable. Hints: "Applies the next time you turn the microphone
  on." (input), "Applies to the next voice reply." (output). Device-list errors show an `ErrorNotice`
  (`audio.devices`) with explanation, optional `Details` and `Retry` that reloads devices only; changes
  queue the debounced settings save.
- **Microphone level**: label "Microphone level" + meter (`role="meter"`, `aria-labelledby`,
  `aria-valuemin=0`, `aria-valuemax=100`, `aria-valuenow=<rounded level × 100>`), filled by
  `voice.micLevel` (0..1) with a 100 ms transition. Hint "Microphone is picking up sound." above 3%,
  else "Speak to test the microphone." (or "Microphone test is unavailable."). A monitor/start error
  replaces the hint with an `ErrorNotice` (`audio.monitor`, explanation + optional `Details`); `Retry`
  restarts the monitor only while audio is usable; the meter is dimmed while the error shows.
- **Output volume** (after a border): label "Output volume" + numeric `N%`; `Slider` 0–100% mapped to
  `playbackVolume` 0..1, step 1; applies live playback immediately through `SetVoiceVolume` and
  persistence via the debounced save; hint "Applies to playback immediately and is saved automatically."
  (or "Live playback is unavailable in this build; the value is still saved." when `available=false`).
  A live `SetVoiceVolume` failure shows a local `ErrorNotice` (`audio.volume`, explanation + optional
  `Details`) below the control; `Retry` repeats the live volume call with the current value when voice
  is available, and stale attempts ignore older results.
- **Monitor lifecycle**: on mount the tab loads `GetAudioDevices()`; once loaded, audio usable and
  the committed `Microphone` capability on, it calls `StartMicMonitor(currentInputDevice)`.
  Changing the input device or Retry restarts it (start supersedes the previous monitor in Go; no
  stop→start race). Leaving the tab (unmount), audio becoming unusable, or `Microphone` turning off
  calls `StopMicMonitor()`. During active capture the backend publishes the level from the
  capture stream without a second monitor stream (the monitor records the device/tap intent).
  `GetAudioDevices()` returns `{available, inputs, outputs}` of `{id, name, isDefault}`; without
  voice bindings it reports unavailable. The Audio-tab meter subscribes to `voice.micLevel`
  locally (`useVoiceMicLevelEvents`), not at `App` level.

## Voice tab

Three cards; invalid fields show the Voice-tab error dot and footer "Fix invalid fields to save".

**Voice controls** — "Independent switches for voice input and spoken replies.":

- **Microphone**: `Switch` `microphoneEnabled` (default on), hint "For voice input. When off, the
  microphone button and input level meter are removed." Turning it off immediately stops an active
  or connecting capture (`disableMic`) without waiting for the save; the Audio-tab input select
  and meter are disabled with `Microphone is off in Settings → Voice.` (speaker/output controls
  stay usable). Edits flush immediately; a failed save stays visible and retryable in the footer;
  committed capability values patch into the store on a successful write even if the following
  refresh fails.
- **Lily's voice**: `Switch` `lilyVoiceEnabled` (default on), hint "For speaking replies aloud.
  Voice input keeps working when off." Turning it off immediately stops current speech playback
  when `playbackMessageId` is set; later replies are silent turns (streamed and persisted without
  TTS/playback), and re-enabling does not resurrect a muted turn. Edits flush immediately. Both
  switches stay editable even when the voice backend is unavailable. Both off gives a plain text
  UI; technical unavailability is distinguished from user disable.

**Speech** — "Speech recognition and speech synthesis. Changes apply to the next voice turn.":

- **STT profile** and **TTS profile** side-by-side `Select`s over `type: "stt"` / `"tts"` profiles, `model
  || id` with endpoint suffix; first item "None (not selected)" → empty id; empty lists show "No profiles
  configured — open Engine profiles" with the tab link.
- **TTS voice**: free-text `ttsVoice` (placeholder "Engine default", max 100 characters, "At most 100
  characters"; hint "Free-text voice name for the TTS provider; leave empty to use the engine or profile
  default."). No provider voice list yet.
- **Phrase length limit**: `Slider` `ttsPhraseLimitRunes` after TTS voice (label "Phrase length limit",
  min 20, max 1000, step 10, default 120) with live readout `<N> characters`; hint "Soft limit: Lily
  waits until at least this many characters of a reply are buffered, then speaks up to the next
  sentence boundary. Lower speaks sooner in shorter phrases; higher gives longer phrases with more
  delay. Applies from the next reply." Linked via `aria-describedby` (the shared `Slider` forwards it to
  its Thumb). Auto-saves and an in-flight reply keeps its splitter —
  [ADR-0018 TTS phrase length limit](../decisions/0018-tts-phrase-limit.md).

**Noise suppression** — "Reduces background noise and Lily's residual echo on the microphone input.
Changes apply live.":

- **Noise suppression**: `Switch` `noiseSuppression` (default on), hint "Suppresses background noise and
  Lily's residual echo from the microphone."; below it `Slider` "Noise suppression level"
  (`noiseSuppressionDb`, 0–40 dB, step 1, default 15) showing `<db> dB`, disabled while the switch is
  off, hint "Maximum attenuation 0–40 dB; higher values suppress more but may make interrupting
  harder.". Only these two controls exist (no Auto mode, filter/guard or barge-in threshold tuning);
  changes auto-save and apply live; the switch off leaves linear echo cancellation running.

## Advanced tab

Two cards; invalid generation parameters or custom prompts light the Advanced-tab error dot and the
footer "Fix invalid fields to save". Generation parameters and the default-model fields on the Model tab
save as one grouped `UpdateDefaultModel` write.

**Generation parameters** — card description "Leave a field empty to keep the parameter unset (null)
and use the backend default; 0 is an explicit value.":

- Fieldset "Generation parameters"; values are edited as strings in a two-column grid; empty → `null`
  in the update, `0` is explicit. `GetSettings` returns materialized defaults, so fields show numbers
  on load; only `seed` is nullable (`""` when null).

| Field | Rule | Hint / key error |
|---|---|---|
| Temperature | 0…2 | "0 — precise, 2 — creative" |
| Top P | (0…1] | "Probability mass of tokens"; "Value must be greater than 0" |
| Top K | integer ≥ 0 | "0 — no limit" |
| Max tokens | integer ≥ 1; with a context window also `≤ floor(window / 4)` | "Reply length limit"; "At most N (a quarter of the W-token context window)" |
| Presence penalty | −2…2 | "Penalty for topics already mentioned" |
| Frequency penalty | −2…2 | "Penalty for frequent repetitions" |
| Seed | integer | "Reproducible replies" |
| Stop sequences | comma-separated, ≤ 4 | placeholder "For example: STOP, END"; hint "Stops generation on substrings, comma-separated (up to 4)." |

- Live validation before sending: "Enter a number", "Whole number required", "Number is too large",
  "Minimum N", "Maximum N", "At most 4 sequences", and the context limit (using the backend's
  materialized default `2048` when Max tokens is empty). Invalid fields get `aria-invalid` and replace
  their hint with the error via `aria-describedby`; footer "Fix invalid fields to save"; Advanced tab
  error dot. A context-window failure is also cued on the Model tab.

**Interruptions** — card description "Voice barge-in and the optional decision model that handles
interruptions.":

- **Voice barge-in (hands-free)**: `Switch` `bargeIn` (default on for fresh and legacy-missing
  settings; explicit saved `false` honored), hint "Lets you interrupt Lily while she is speaking —
  works with speakers or headphones. Lily cancels her own voice from the microphone; turn off for
  half-duplex if she still interrupts herself. A headset's hardware mute switch isn't visible to
  Lily, so barge-in cannot work while muted.". Echo cancellation is always on with the microphone
  and has no off switch ([ADR-0013 echo cancellation](../decisions/0013-echo-cancellation.md)). No
  new interruption preference exists; the default interruption behavior (interrupting Lily counts
  as a new message) depends on default barge-in on (item 55, implemented for single-user
  preproduction by item 64). P3/P6 owner-hardware verification remains pending before hardware
  acceptance; `EchoGateEnforce` stays rejected and no automatic microphone opening exists.
- **Decision model (interruption arbiter)**: `Select` over `type: "decision"` profiles only; first item
  "None (treat interruption as a new message)". Helper text: "Optional decision model that picks
  yield, continue or retort when you speak during playback; retort replies are written by the main LLM
  with the retort prompt under “Decision and retort prompts”. With barge-in on and no Decision model
  selected, Lily stops speaking and treats what you say as a new message. Used when voice barge-in is
  on.". Empty list → "open Engine profiles".
- **Decision and retort prompts**: `Collapsible` (collapsed by default; open state is local to the
  Settings screen and survives tab switches), trigger is an outline full-width button with "Decision
  and retort prompts" and a chevron. An invalid custom prompt while the disclosure is closed shows "One
  of the custom prompts is invalid." with a "Review prompts" link beside the trigger; the link opens the
  disclosure and focuses the offending textarea (decision prompt first, else retort), and the trigger is
  described by the invalid text. Expanded:
  - **Built-in decision prompt**: read-only scrollable `<pre>` showing `arbiterDefaultPrompt` from
    `GetSettings()` (fallback "Built-in prompt is provided by the backend.").
  - **Custom decision prompt (replaces built-in)**: `Textarea` `arbiterSystemPrompt` (placeholder "Leave
    empty to use the built-in prompt shown above", max 8000 characters, validation "At most 8000
    characters"), "Reset to default" button (disabled when empty) setting it to `""`; hint "Outcome
    choices yield / continue / retort stay fixed; custom text replaces the built-in prompt. Only used
    when a decision model is selected.".
  - **Built-in retort prompt**: read-only `<pre>` showing `arbiterRetortDefaultPrompt` (fallback
    "Built-in retort prompt is provided by the backend.").
  - **Custom retort prompt (appended to the main LLM system prompt for retort replies)**: `Textarea`
    `arbiterRetortPrompt` (same length rule/placeholder), "Reset to default"; hint "Used only for retort
    replies; yield replies use no instruction and continue replies are queued. The prompt is transient
    and is not stored in the conversation.".

## Engine profiles tab

Title "Engine profiles", description "Configure LLM, STT, TTS and decision engines and their API keys.
Profiles and keys apply to the next message or voice turn.", header "Add profile".

- **Groups**: "LLM profiles", "STT profiles", "TTS profiles", "Decision profiles" (empty "No <kind>
  profiles yet."). Each row: `id`, secret badge (`Key: env|.env|keyring|none`; tooltip `Key <ref>:
  <source label> (stored in keyring)` or without that suffix), engine display name/id, endpoint, model,
  derived key name (`LILY_<TYPE>_<ID>`), Edit and Delete. Delete uses inline confirmation ("Delete this
  profile? Delete / Cancel") and stays inline even while the edit dialog is available; a delete or
  backend "in use" error (`ErrProfileInUse`) shows an `ErrorNotice` (`profiles.delete`, explanation +
  action, native `Details` with the diagnostic when present, no `Retry` button) under the
  confirmation, the confirmation stays visible and the profile stays; the Delete button remains to
  repeat the action. Successful delete also
  removes its derived keyring credential in Go (best effort; env/`.env` entries stay). Loading "Loading
  profiles…"; initial load or reload failure shows an `ErrorNotice` (`profiles.load`, explanation +
  action, native `Details` when a diagnostic exists, `Retry` calling the profiles reload only), both
  with and without an existing snapshot.
- **Add profile stays inline** (item 46, implemented): "Add profile" opens the `ProfileForm` inline at
  the bottom of the card (`mode="create"`, header "New profile", "Cancel" and "Close profile form").
  A successful create transitions the saved profile into the edit dialog opened with "Profile saved."
  as the initial status (the create form closes). While a profile save or key operation is pending,
  row actions and Add are disabled.
- **Edit profile opens a modal dialog** (item 46, implemented): Edit opens a controlled Radix `Dialog`
  in the main window (not a separate native window) titled "Edit profile: <id>", description "Update
  connection, parameters and API key. Type and ID cannot be changed after creation.", close button
  aria-label "Close profile dialog", content `max-w-2xl` with a scrollable form body. Type and ID stay
  locked in edit mode.
  - Dismissal and pending work: outside pointer/interaction dismissal is prevented; `Cancel`/`Close`,
  the header close button and Esc close only when no profile save or key operation is pending; while
    pending, Esc is prevented and close/cancel controls are disabled, and duplicate submits are
    ignored. A `Close` or `Cancel` discards only unsaved profile fields (the form unmounts/resets);
    API-key `Set`/`Replace` and `Clear` are immediate, persisted operations independent of the dialog
    and are not reverted by `Cancel`/`Close` (the key section states this). The server-reload error
    after a save is local to the dialog: an `ErrorNotice` (`profiles.load`, explanation + action,
    native `Details` with the diagnostic, `Retry` rerunning the profiles reload only); it never
    resubmits the profile save and does not close the dialog or discard form input.
  - Save behavior: an edit save keeps the dialog open and the form shows "Profile saved."; a snapshot
    sync updates the selected profile only when the reload succeeded and keeps a stale snapshot from
    overwriting the saved selection; a save completion for a closed or another selected profile is
    ignored. Focus is trapped by the dialog and restored on close to the Edit button that opened it,
    or to `Add profile` when that trigger is gone.
- **Profile form** (shared by inline create and edit dialog): Type select (LLM/STT/TTS/Decision;
  disabled in edit, hint "Type and ID cannot be changed after creation."), Profile ID (unique per type; pattern
  `^[A-Za-z0-9][A-Za-z0-9_-]{0,63}$`), Engine select from that type's descriptors (hint "DisplayName
  (id): description"; unregistered saved engine shows `<engine> (not registered)`), Endpoint, Model,
  read-only key-name section, API key section, then engine parameters. There is **no Secret reference
  input**: the key name is derived and shown read-only as type/id are entered (`LILY_<TYPE>_<ID>`; key
  section appears once the id is valid). Unknown descriptor: existing parameters are kept and the form
  shows `Engine descriptor unavailable for "<engine>"; existing parameters are preserved and saving is
  disabled.` (edit) or `Engine descriptor unavailable for "<engine>"; select a registered engine.`
  (create), Save/Create disabled. Buttons "Create profile"/"Save profile" (and `Cancel` in create /
  `Close` in edit); form aria-label "New profile" or "Edit profile <id>". Decision placeholders like
  `https://openrouter.ai/api/v1`, model `typesafe/jev-1.14`. "Profile saved." on success (status line
  with check icon). A create/update failure (including backend validation or derived-reference
  collisions) shows `ErrorNotice` (`profiles.save`, explanation + action, native `Details` with the
  diagnostic when present, no `Retry` button — the Save/Create button remains to retry the action);
  form input stays, and editing a field clears the notice. Client/field validation (ID pattern,
  required fields, parameter specs, unavailable descriptor) stays inline under its field or the form
  without `ErrorNotice`.
- **Engine parameters** (from `EngineDescriptor.params` when non-empty): string/number/integer inputs
  (min/max/step from the spec, integer step 1), boolean `Switch` (schema default `false`, no tri-state,
  sent explicitly as `true`/`false`), enum `Select` (optional empty item `Default (<value>)` when the
  schema has a default, else `Not set`), required `*`, help text, live validation ("Required", "Enter a
  number", "Whole number required", "Number is too large", "Minimum N", "Maximum N", "Unsupported
  value"); defaults prefill from the schema; the backend validates final values. Optional price params
  (USD; `price_input_per_mtok`/`price_output_per_mtok` for LLM/decision, cached/cache-write for LLM,
  `price_per_minute` for STT, `price_per_mchar` for TTS) are ordinary optional number fields (min 0, no
  default, prefilled empty) with help "Leave empty if you do not know the price; unpriced calls show no
  cost." / "Optional; empty = same as input price."; empty stays omitted on save (unpriced), `0` is
  saved as free.
- **API key (write-only)**: derived key name read-only; password input (placeholder "New value for
  <ref>") with Set/Replace and Clear; helper "Write-only value, never shown again after saving. Stored
  under the key name `<ref>`."; shown in create mode once the derived name is valid. Status pill shows
  the source ("From environment", "From .env", "Stored in keyring", "Not set"). Keyring unavailable
  (snapshot-level `keyringAvailable` probe, works on a fresh install with zero profiles): notice "Keyring
  is unavailable; the key is read from environment or .env only." with controls disabled. When
  env/`.env` provides the key: notice that it overrides the keyring and saving here will not change the
  effective key while `<ref>` is set externally. The key section states "Set and Clear apply
  immediately and are not reverted by Cancel or Close; only unsaved profile fields are discarded.".
  Inline "Key stored."/"Key cleared."; a set/clear failure shows a local `ErrorNotice`
  (`secret.set`/`secret.clear`, explanation + action, native `Details` with the diagnostic when
  present); `Retry` appears only while the repeat is still meaningful and controls are enabled — for
  `secret.set` the password input still has a non-empty value, for `secret.clear` the key is still
  `keyringStored`. While a key operation is pending the input and buttons are disabled, the form shows
  "Key operation in progress…" when locked, and profile/dialog dismissal and saves are blocked.
  Set/Replace disabled for an empty value, Clear disabled unless `keyringStored`; input clears after
  save; the key value is never shown. Old generic names (`OPENAI_API_KEY`, `OPENROUTER_API_KEY`) are
  not read for profiles; keys are entered per profile or set under the derived env/`.env` name.

## Accessibility

- Radix `Tabs` triggers; invalid Voice and Advanced triggers carry the sr-only "(has validation errors)"
  next to a decorative dot; the footer is `role="status" aria-live="polite"` and its failure notice uses
  `role="none"` inside the live region to avoid a duplicate announcement.
- Params and `ttsVoice` use `aria-invalid`/`aria-describedby` and replace their hint with the error;
  the Model Max tokens cue uses `aria-describedby`; device selects use `Label htmlFor`; the meter is
  `role="meter"` with `aria-labelledby` and `aria-valuemin/max/now`; `Slider` forwards
  `aria-describedby` to its Thumb. The `Voice controls` switches are native `Switch`es with
  `Label htmlFor` and `aria-describedby` hints; the Settings panel mini-meter is decorative
  (`aria-hidden`) and non-interactive (the Chat recording meter is likewise `aria-hidden`).
- Interruption prompts use a `Collapsible` button (chevron `aria-hidden`); a closed disclosure with an
  invalid prompt is described by its "One of the custom prompts is invalid." note and the "Review
  prompts" link opens and focuses the offending textarea. All controls are native and in focus order;
  param labels use standard Latin names (Temperature, Top P, …).
- The profile edit dialog uses Radix Dialog focus containment; focus returns to the Edit trigger (or
  Add profile). Pending save/secret operations disable dismissal controls and prevent Esc. The edit
  dialog is an accepted exception to "minimum of modals" (item 46).

## Limitations and pending gates

- No TTS voice list from the provider; `ttsVoice` is free text.
- No migration from legacy `config.json` engine sections: profiles are created in the app
  (`profiles.json`); legacy keys are ignored.
- Changes apply to the next message or voice turn (arbiter config to the next barge-in attempt);
  exceptions: voice capabilities immediately (reconciled on runtime after a committed write, and
  off gestures stop capture/playback immediately), volume immediately to playback, `bargeIn` to the
  next frame/speech decision, input device to the next microphone-on intent, output device to the
  next playback stream, phrase limit from the next reply.
- Context window: the profile form prefills the schema default `16384` only for a new profile, keeps an
  absent stored value empty when editing, and omits an empty numeric field on save (matching "leave
  empty for no trimming"). A window smaller than system prompt + new message fails the turn with
  `ErrContextBudgetExhausted` before any model call; `maxTokens` above a quarter of the window is
  blocked with "At most N (a quarter of the W-token context window)".
- No arbiter profile by default (`arbiterProfileId` empty): any speech during `speaking` yields
  immediately; deleting the selected profile is blocked while in use.
- `bargeIn` defaults on for fresh and legacy-missing settings; explicit saved `false` is honored
  (item 55, implemented by item 64; [voice.md](voice.md)). P3/P6 owner-hardware verification
  remains pending before hardware acceptance.
- Browser mock fakes audio devices, automatic capture levels, permission enforcement, a simulated
  ~100 ms microphone monitor stream and the `preserveThinking` setting (`DEFAULT_PRESERVE_THINKING`),
  and seeds two LLM profiles (`openai-main` default and `openai-fast`) for the composer selector;
  `lily.settings.mockSaveError=1` covers failed capability saves (with immediate off gestures still
  stopping mock capture/playback) and failed selector writes; `lily.settings.mockRefreshError=1`
  covers the refresh-only failure path.
- UI copy is English only; Russian localization is accepted, feature doc only (item 47,
  [localization](../features/localization.md)).
- No `Small model` selector yet: new conversations keep "New conversation" until the setting
  (item 62, accepted and planned) ships; manual conversation rename is implemented separately
  (item 56).
- Item 61 residual: per-message reply `Retry` remains item 43 work; all settings and profile surfaces
  use the shared `ErrorNotice` policy, and field/client validation stays inline.
- Planned but not implemented: default barge-in on and its interruption default (item 55), the
  `Small model` selector (item 62), and message queue/localization (items 42/47/59). Voice
  capability toggles (items 48, 54) and the composer global LLM profile selector with Settings
  integration (item 63) are implemented.

## Verification and pending gates

- Rules rely on `frontend/src/features/settings/**`, `stores/settingsSave.ts`,
  `stores/settingsStore.ts`, `stores/profileSwitch.ts` and `features/chat/llmProfileSelector.ts`;
  `node:test` covers
  `stores/settingsSave.ts` (statuses `idle`/`pending`/`saving`/`write-failed`/`refresh-failed`/`saved`;
  failure operation mapping; error dismissal keeps a failed write/reload non-Saved and retryable;
  immediate capability flush and successful-capability patching), `stores/profileSwitch.ts`
  (pending/in-flight/failed/unrefreshed/committed priority, latest-settlement, failed-switch
  cleanup), `features/chat/llmProfileSelector.ts` (options, disabled/placeholder states, target
  quarter-window validation), `features/settings/settingsDraft.ts`
  (incl. capability fields), `defaultModelGroup.ts` (grouped serialize, empty LLM profile,
  context-window quarter rule), `settingsValidation.ts` (tab dots, closed-prompt invalid, Model cue)
  and `profileDialog.ts` (create-to-edit transition, save stays open, stale save/snapshot guards);
  `features/voice/VoicePanel.tsx`, `VoiceDashedLevelMeter.tsx`, `VoiceLevelMeter.tsx`,
  `voicePanelMode.ts`, `useVoiceMicLevel.ts` and `stores/voiceLifecycle.ts` cover the
  voice control/Audio gating rules
  ([voice.md](voice.md#verification-and-pending-gates)); other helpers and component tests are
  pending (Vitest planned, [testing.md](../standards/testing.md)).

## References

- [settings-contracts.md](../architecture/settings-contracts.md) — validation, compatibility, update
  semantics; [frontend-state.md](../standards/frontend-state.md) — retry and concurrent edits
- [ADR-0009 profiles and secrets](../decisions/0009-profiles-and-secrets.md),
  [ADR-0014 LLM context budget](../decisions/0014-llm-context-budget.md),
  [ADR-0015 audio devices and mic monitor](../decisions/0015-audio-devices-and-mic-monitor.md),
  [ADR-0018 TTS phrase length limit](../decisions/0018-tts-phrase-limit.md),
  [ADR-0026 independent voice capabilities, playback suppression and conversational metering](../decisions/0026-voice-capabilities-playback-suppression-and-metering.md)
- [ui-ux.md](ui-ux.md) ([errors and feedback](ui-ux.md#errors-and-feedback)); [voice.md](voice.md);
  [chat.md](chat.md);
  [product-decisions.md](../product-decisions.md) — items 37, 45–48, 53–56, 58, 60–63
