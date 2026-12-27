# Settings

Status: Current
Scope: settings screen — tabbed layout, auto-save feedback, Model, Audio, Voice and Engine profiles tabs,
engine parameter forms and write-only secrets. Validation/update semantics:
[settings-contracts.md](../architecture/settings-contracts.md); retry and concurrent-edit handling:
[frontend-state.md](../standards/frontend-state.md). Shared UX: [ui-ux.md](ui-ux.md); voice behaviour:
[voice.md](voice.md).

## Layout and tabs

- Full-height flex column: scrollable area with a centered column (`max-w-4xl`, 896 px) and a sticky
  status footer pinned below it on every tab. Header "Settings", subtitle "Changes are saved
  automatically and apply to the next message or voice turn.".
- `Tabs`: **Model**, **Audio**, **Voice**, **Engine profiles** (default `model`). Model and Voice
  triggers show a small destructive dot (`TabErrorDot`, sr-only "(has validation errors)") while their
  fields are invalid.
- Planned (item 45, not implemented): an Advanced settings group gathers generation parameters and
  the Decision model (today on the Model and Voice tabs) together with the arbiter and
  interruption-behavior settings.
- Settings edits auto-save 300 ms after the last change (no Save button); profile create/edit/delete and
  secret set/clear are immediate calls with their own inline statuses. The Engine profiles tab keeps its
  content mounted (`forceMount`, hidden when inactive) so in-progress forms and secret inputs survive
  tab switches.
- Screen states: first load → centered spinner "Loading settings…"; load failure with no data → error
  text (or "Could not load settings.") + outline "Retry".
- The conversation list is hidden in Settings, so the same single background-generation indicator
  as in the sidebar appears on the `Chat` nav item while any reply is generating (item 60,
  implemented: static incomplete-ring icon in the accent color, tooltip `Generating reply`,
  accessible description via `aria-describedby`, polite state-change announcement without
  navigation spam; [chat.md](chat.md#conversation-list)).
- Planned (item 61, not implemented): settings errors use a localizable explanation + expandable
  `Details` (original bounded, secret-redacted diagnostic text, plain text only) + `Retry` where
  applicable; errors stay field-level or in the footer. `Retry` repeats the specific failed
  operation (settings refresh or only the failed fields); no `Retry` when the fix is an action (bad
  key, missing profile, validation error). The current verbatim wording below stays until shipped.

## Auto-save and footer

- Footer (`role="status" aria-live="polite"`): status left; outline "Retry" right whenever a write failed
  or a reload after writes failed and no save is in progress (also after the error text is dismissed).
- Priority: saving/pending → spinner + "Saving…"; failed write/reload → destructive truncated clickable
  error text (click dismisses only the text, full text in `title`), or fallback "Not saved" / "Could not
  reload settings" once dismissed; any invalid field → "Fix invalid fields to save"; saved → check icon +
  "Saved"; else empty. Dismissing an error never implies success.
- Edits are debounced (`SETTINGS_SAVE_DEBOUNCE_MS` 300 ms), saved in serialized batches (latest value
  wins), and flushed when leaving the screen or on `beforeunload`. Invalid values are not sent. The form
  re-syncs from re-read `GetSettings()` after saves without overwriting edits made meanwhile. A failed
  save is retried together with the next edit; a failed reload is retried by "Retry" alone.

## Model tab

Card "Default model", description "LLM profile, system prompt and default generation parameters.".

- **LLM profile**: `Select` ("LLM profile", placeholder "Select a profile"); options show
  `profile.model || profile.id` with endpoint as muted suffix; from the profiles snapshot; empty list →
  "No profiles configured — " + inline link button "open Engine profiles". A setup wizard for a
  missing LLM profile is deferred future work (item 53); the inline hint stays.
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
  capabilities).
- **Preserve reasoning**: bordered `Switch` row, label "Preserve reasoning" (`htmlFor`), hint "Send saved
  reasoning back to the model in the conversation history. Applies from the next reply." linked with
  `aria-describedby`; default on; auto-saves via the 300 ms debounce (`updatePreserveThinking`); applies
  from the next reply (the current reply's own tool-loop round reasoning is always sent).
- **System prompt**: `Textarea` (4 rows), placeholder "Define how Lily should behave…".
- **Generation params**: fieldset "Generation parameters", note "Leave a field empty to keep the
  parameter unset (null) and use the backend default; 0 is an explicit value.". Values are edited as
  strings in a two-column grid; empty → `null` in the update, `0` is explicit. `GetSettings` returns
  materialized defaults, so fields show numbers on load; only `seed` is nullable (`""` when null).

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
  their hint with the error via `aria-describedby`; footer "Fix invalid fields to save"; Model tab error
  dot.

## Audio tab

Single card `AudioSettingsSection`, title "Audio devices", description "Microphone and speaker
selection, input level test and output volume.". When voice status is loaded and not usable
(`available=false`, or the device probe reports `available=false`): muted line "Voice is unavailable in
this build; audio devices cannot be listed.", selectors and meter disabled, meter hint "Microphone test
is unavailable.".

- **Microphone (input)** and **Speaker (output)**: side-by-side `Select`s. First item "System default"
  (`""`); options are the device name with " (default)" for the default device. A saved ID not in the
  list adds "Unavailable device — select another" (or "Loading devices…" before the first load settles)
  so the saved value stays visible and switchable. Hints: "Applies the next time you turn the microphone
  on." (input), "Applies to the next voice reply." (output). Device-list errors show error + "Retry".
  Changes queue the debounced settings save.
- **Microphone level**: label "Microphone level" + meter (`role="meter"`, `aria-labelledby`,
  `aria-valuemin=0`, `aria-valuemax=100`, `aria-valuenow=<rounded level × 100>`), filled by
  `voice.micLevel` (0..1) with a 100 ms transition. Hint "Microphone is picking up sound." above 3%,
  else "Speak to test the microphone." (or "Microphone test is unavailable."). A monitor/start error
  replaces the hint with a destructive `role="alert"` line + "Retry" that restarts the monitor; the meter
  is dimmed while the error shows.
- **Output volume** (after a border): label "Output volume" + numeric `N%`; `Slider` 0–100% mapped to
  `playbackVolume` 0..1, step 1; calls `VoiceService.SetVolume` immediately (live playback), persistence
  via the debounced save; hint "Applies to playback immediately and is saved automatically." (or "Live
  playback is unavailable in this build; the value is still saved." when `available=false`).
- **Monitor lifecycle**: on mount the tab loads `GetAudioDevices()`; once loaded and audio usable it
  calls `StartMicMonitor(currentInputDevice)`. Changing the input device or Retry restarts it (start
  supersedes the previous monitor in Go; no stop→start race). Leaving the tab (unmount) or audio becoming
  unusable calls `StopMicMonitor()`. `GetAudioDevices()` returns `{available, inputs, outputs}` of `{id,
  name, isDefault}`; without voice bindings it reports unavailable.

## Voice tab

Two cards; invalid fields show the Voice-tab error dot and footer "Fix invalid fields to save".

- Planned (items 48, 54, not implemented): two independent persistent toggles — `Microphone` (voice
  input; disabling removes the mic button and level meter) and `Lily's voice` (TTS playback;
  disabling keeps voice input working); both disabled = plain text UI; both enabled by default.
  Technical unavailability is distinguished from user disable (reason shown at the disabled
  control); Settings can stop an already active capture session
  ([voice.md](voice.md#planned-voice-panel-placement)).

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

**Interaction** — "Voice barge-in, noise suppression and the interruption decision model.":

- **Voice barge-in (hands-free)**: `Switch` `bargeIn` (default off until the manual hardware smoke gate),
  hint "Lets you interrupt Lily while she is speaking — works with speakers or headphones. Lily cancels
  her own voice from the microphone; turn off for half-duplex if she still interrupts herself. A
  headset's hardware mute switch isn't visible to Lily, so barge-in cannot work while muted.". Linear
  echo cancellation is always on with the microphone and has no off switch
  ([ADR-0013 echo cancellation](../decisions/0013-echo-cancellation.md)). Planned (item 55, not
  implemented): default barge-in on; `bargeIn` stays default `false` until the echo-cancellation fix
  and the P6 hardware verification pass.
- **Noise suppression**: `Switch` `noiseSuppression` (default on), hint "Suppresses background noise and
  Lily's residual echo from the microphone."; below it `Slider` "Noise suppression level"
  (`noiseSuppressionDb`, 0–40 dB, step 1, default 15) showing `<db> dB`, disabled while the switch is
  off, hint "Maximum attenuation 0–40 dB; higher values suppress more but may make interrupting
  harder.". Only these two controls exist (no Auto mode, filter/guard or barge-in threshold tuning);
  changes auto-save and apply live; the switch off leaves linear echo cancellation running.
- **Decision model (interruption arbiter)**: `Select` over `type: "decision"` profiles only; first item
  "None (no arbiter; yield immediately)". Helper text: "Optional decision model that picks yield,
  continue or retort when you speak during playback; retort replies are written by the main LLM with the
  retort prompt under “Decision and retort prompts (advanced)”. Empty = Lily yields immediately. Used
  when voice barge-in is on.". Empty list → "open Engine profiles". Planned (item 45, not
  implemented): the Decision model, arbiter settings and interruption-behavior settings move into the
  Advanced settings group; the default interruption behavior is that interrupting Lily counts as a
  new message.
- **Decision and retort prompts (advanced)**: `Collapsible` (collapsed by default), trigger is an
  outline full-width button with "Decision and retort prompts (advanced)" and a chevron. Expanded:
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
  profile? Delete / Cancel"); a backend "in use" error (`ErrProfileInUse`) shows by the confirmation and
  the profile stays. Successful delete also removes its derived keyring credential in Go (best effort;
  env/`.env` entries stay). Loading "Loading profiles…"; load error + "Retry".
- Planned (item 46, not implemented): editing an engine profile opens in a separate dialog/modal
  window instead of the inline form (accepted exception to "minimum of modals").
- Planned (item 61, not implemented): profile form errors, device-list errors and monitor errors
  switch to the localizable explanation + expandable `Details` + `Retry` wording; field errors stay
  field-level, `Retry` repeats only the failed call where it helps.
- **Profile form** (inline): Type select (LLM/STT/TTS/Decision; disabled in edit, hint "Type and ID
  cannot be changed after creation."), Profile ID (unique per type; pattern
  `^[A-Za-z0-9][A-Za-z0-9_-]{0,63}$`), Engine select from that type's descriptors (hint "DisplayName
  (id): description"; unregistered saved engine shows `<engine> (not registered)`), Endpoint, Model,
  read-only key-name section, API key section, then engine parameters. There is **no Secret reference
  input**: the key name is derived and shown read-only as type/id are entered (`LILY_<TYPE>_<ID>`; key
  section appears once the id is valid). Unknown descriptor: existing parameters are kept and the form
  shows `Engine descriptor unavailable for "<engine>"; existing parameters are preserved and saving is
  disabled.` (edit) or `Engine descriptor unavailable for "<engine>"; select a registered engine.`
  (create), Save/Create disabled. Buttons "Create profile"/"Save profile". Decision placeholders like
  `https://openrouter.ai/api/v1`, model `typesafe/jev-1.14`. "Profile saved." on success; backend
  validation errors (incl. derived-reference collisions) inline under the form.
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
  effective key while `<ref>` is set externally. Inline "Key stored."/"Key cleared."; Set/Replace
  disabled for an empty value, Clear disabled unless `keyringStored`; input clears after save; the key
  value is never shown. Old generic names (`OPENAI_API_KEY`, `OPENROUTER_API_KEY`) are not read for
  profiles; keys are entered per profile or set under the derived env/`.env` name.

## Accessibility

- Radix `Tabs` triggers; invalid tabs carry the sr-only "(has validation errors)" next to a decorative
  dot; the footer is `role="status" aria-live="polite"`.
- Params and `ttsVoice` use `aria-invalid`/`aria-describedby` and replace their hint with the error;
  device selects use `Label htmlFor`; the meter is `role="meter"` with `aria-labelledby` and
  `aria-valuemin/max/now`; `Slider` forwards `aria-describedby` to its Thumb.
- Advanced prompts use a `Collapsible` button (chevron `aria-hidden`); all controls are native and in
  focus order; param labels use standard Latin names (Temperature, Top P, …).

## Limitations and pending gates

- No TTS voice list from the provider; `ttsVoice` is free text.
- No migration from legacy `config.json` engine sections: profiles are created in the app
  (`profiles.json`); legacy keys are ignored.
- Changes apply to the next message or voice turn (arbiter config to the next barge-in attempt);
  exceptions: volume immediately to playback, `bargeIn` to the next frame/speech decision, input device
  to the next microphone-on intent, output device to the next playback stream, phrase limit from the
  next reply.
- Context window: the profile form prefills the schema default `16384` only for a new profile, keeps an
  absent stored value empty when editing, and omits an empty numeric field on save (matching "leave
  empty for no trimming"). A window smaller than system prompt + new message fails the turn with
  `ErrContextBudgetExhausted` before any model call; `maxTokens` above a quarter of the window is
  blocked with "At most N (a quarter of the W-token context window)".
- No arbiter profile by default (`arbiterProfileId` empty): any speech during `speaking` yields
  immediately; deleting the selected profile is blocked while in use.
- `bargeIn` stays default off until the echo-cancellation fix and the manual P6 hardware
  verification pass (item 55 accepts default barge-in on; [voice.md](voice.md)).
- Browser mock fakes audio devices, a simulated ~100 ms microphone monitor stream and the
  `preserveThinking` setting (`DEFAULT_PRESERVE_THINKING`).
- UI copy is English only; Russian localization is accepted, feature doc only (item 47,
  [localization](../features/localization.md)).
- No `Small model` selector yet: new conversations keep "New conversation" until the setting
  (item 62, accepted and planned) ships; manual conversation rename is implemented separately
  (item 56).
- Planned but not implemented: the Advanced settings group (item 45), the two voice-disable toggles
  (items 48, 54), the profile edit modal (item 46), default barge-in on (item 55), the `Small model`
  selector (item 62) and the error wording policy (item 61).

## Verification and pending gates

- Rules rely on `frontend/src/features/settings/**` and `stores/settingsSave.ts`; `node:test` covers
  `stores/settingsSave.ts` (statuses `idle`/`pending`/`saving`/`write-failed`/`refresh-failed`/`saved`;
  error dismissal keeps a failed write/reload non-Saved and retryable) and
  `features/settings/settingsDraft.ts`; other helpers and component tests are pending (Vitest planned,
  [testing.md](../standards/testing.md)).

## References

- [settings-contracts.md](../architecture/settings-contracts.md) — validation, compatibility, update
  semantics; [frontend-state.md](../standards/frontend-state.md) — retry and concurrent edits
- [ADR-0009 profiles and secrets](../decisions/0009-profiles-and-secrets.md),
  [ADR-0014 LLM context budget](../decisions/0014-llm-context-budget.md),
  [ADR-0015 audio devices and mic monitor](../decisions/0015-audio-devices-and-mic-monitor.md),
  [ADR-0018 TTS phrase length limit](../decisions/0018-tts-phrase-limit.md)
- [ui-ux.md](ui-ux.md); [voice.md](voice.md); [chat.md](chat.md);
  [product-decisions.md](../product-decisions.md) — items 37, 45–48, 53–56, 58, 60–62
