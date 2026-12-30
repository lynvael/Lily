# Settings

Status: Current
Scope: settings screen — tabs, auto-save feedback, Model/Audio/Voice/Advanced/Engine profiles tabs,
voice panel slot, parameter forms, profile edit dialog and write-only secrets. Validation/updates:
[settings-contracts.md](../architecture/settings-contracts.md); retry/concurrency:
[frontend-state.md](../standards/frontend-state.md); shared UX: [ui-ux.md](ui-ux.md); voice:
[voice.md](voice.md); chat: [chat.md](chat.md#composer).

## Layout and tabs

- Scrollable centered column (`max-w-4xl`) with the voice panel (`bottomPanel`,
  [voice.md](voice.md#voice-panel)) above a sticky status footer on every tab, outside the scrolling
  content, also in the loading and `settings.load` error branches. Header "Settings", subtitle
  "Changes are saved automatically and apply to the next message or voice turn.".
- `Tabs`: **Model**, **Audio**, **Voice**, **Advanced**, **Engine profiles** (default `model`). Voice
  and Advanced show a destructive dot + sr-only "(has validation errors)" while invalid. Model has no
  dot (no local validation); its Max tokens cue reflects the Advanced quarter-window rule. An empty
  LLM profile is valid (fresh install has no error state).
- Validation ownership: generation parameters and custom arbiter prompts → Advanced; `ttsVoice` →
  Voice; Max tokens' context-window limit → Advanced, cued on Model. Generation parameters and the
  Decision model moved from Model/Voice to Advanced (item 45).
- Auto-save: 300 ms after the last change (no Save button), except the two voice capability switches
  (immediate flush); profile create/edit/delete and secret set/clear are immediate with inline
  statuses. Chat's global LLM profile selector shares the serialized queue with an immediate grouped
  `UpdateDefaultModel` write; Settings keeps its debounce. Model and Advanced send one complete
  grouped default-model write; editing either tab serializes the latest group
  ([frontend-state.md](../standards/frontend-state.md#settings-draft-and-autosave)). Engine profiles
  stays mounted so create forms and secret inputs survive tab switches; editing opens a modal dialog.
- First load → centered spinner "Loading settings…"; load failure with no data → `ErrorNotice`
  (`settings.load`: explanation + action, native `Details` when a diagnostic exists, `Retry`) in a
  centered card.
- The conversation list is hidden, so the same single background-generation indicator appears on the
  `Chat` nav item while any reply generates (item 60: static incomplete-ring icon in the accent
  colour, tooltip `Generating reply`, accessible description, polite announcement;
  [chat.md](chat.md#conversation-list)).
- All errors use the shared `ErrorNotice` policy (item 61; [ui-ux.md](ui-ux.md#errors-and-feedback))
  with field validation inline. `Retry` repeats only the failed operation: `profiles.load` reload-only;
  none for `profiles.save`/`profiles.delete` (Save/Create or Delete remains); secret set/clear only
  while the input/key still permits a meaningful repeat.

## Auto-save and footer

- Footer (`role="status" aria-live="polite"`): status left; outline "Retry" right whenever a write or
  post-write reload failed and no save is in progress (also after dismiss).
- Failed write/reload → `ErrorNotice` with `role="none"` inside the footer status region
  (`settings.save`/`settings.refresh`, explanation + action, native `Details`, `Retry` calling the
  save retry, close `X` "Dismiss error"). Dismiss hides only the diagnostic text: the footer keeps
  "Not saved" / "Could not reload settings" and the outline "Retry" until a retry succeeds; dismissal
  never implies success.
- Priority: saving/pending → spinner + "Saving…" (failure notice hidden); failed write/reload → the
  notice or fallback; invalid field → "Fix invalid fields to save"; saved → check icon + "Saved";
  else empty.
- Debounced edits save in serialized batches (latest wins), flush on leaving or `beforeunload`;
  invalid values are not sent; the form re-syncs from re-read settings without overwriting edits made
  meanwhile. A failed save retries with the next edit; a failed reload retries by "Retry" alone (no
  writes resent). Queue rules: [frontend-state.md](../standards/frontend-state.md#settings-draft-and-autosave).
- Capability switches (`microphoneEnabled`, `lilyVoiceEnabled`) flush immediately; after a successful
  write committed values patch into the store even if the refresh fails. Immediate off gestures do not
  wait for persistence: `Microphone` off calls `disableMic` when voice is available and capture is
  active, desired or pending; `Lily's voice` off calls `stopPlayback(playbackMessageId)` when a
  playback id is present ([voice.md](voice.md#stop-playback)).

## Model tab

Card "Default model", description "LLM profile, context window, system prompt and reasoning." Keeps
LLM profile, context window, preserve reasoning and system prompt; Generation parameters moved to
Advanced (item 45) and save in the same grouped payload.

- **LLM profile**: `Select` ("LLM profile", placeholder "Select a profile"); options show
  `profile.model || profile.id` with endpoint as muted suffix; empty list → "No profiles configured —
  " + inline link "open Engine profiles". A setup wizard is deferred (item 53). During a pending
  composer switch, Model shows the effective pending profile and validation uses it; edits carry the
  pending target. An explicit Settings choice (previous committed or a third profile) takes precedence
  and saves without silent rewrite.
- **Small model** (planned, item 62, not implemented): optional `Select` under the main profile,
  default `Off`; options are existing `llm` profiles (including the main one if consciously chosen);
  a dedicated profile type and silent use of the main model are rejected. Hint `Used to generate
  conversation titles. May incur additional usage costs.` Choosing another provider is visible (the
  first exchange content will be sent to it). Scope: conversation auto-titles only; no other
  auxiliary tasks or separate selectors designed ahead. Open items: [small-model](../features/small-model.md).
- **Context window** (read-only): box, label "Context window", hint "Set on the LLM profile
  (context_window); conversation history is trimmed to fit."; right side `${window} tokens` or "Not
  set — conversation history is not trimmed", plus "Open Engine profiles" switching to that tab.
  Reads the selected profile's stored value. When Max tokens in Advanced violates the quarter-window
  rule, shows "Max tokens in Advanced: <error>." and link "Fix Max tokens in Advanced" (switches to
  Advanced, focuses Max tokens, scrolls it into view; same validation incl. materialized `2048`, no
  Model dot).
- **Preserve reasoning**: `Switch` row, label "Preserve reasoning", hint "Send saved reasoning back
  to the model in the conversation history. Applies from the next reply." with `aria-describedby`;
  default on; 300 ms debounced save; applies from the next reply (current reply's own tool-loop round
  reasoning is always sent).
- **System prompt**: `Textarea` (4 rows), placeholder "Define how Lily should behave…".

## Audio tab

Single card "Audio devices", description "Microphone and speaker selection, input level test and
output volume.". When voice is loaded and unusable (`available=false` or device probe unavailable):
muted line "Voice is unavailable in this build; audio devices cannot be listed.", selectors and meter
disabled, meter hint "Microphone test is unavailable.". When `Microphone` is off, the microphone
select and meter are disabled with reason `Microphone is off in Settings → Voice.` (also the meter
hint) and the monitor is suppressed; speaker selection and output volume stay usable; a permitted but
unavailable backend keeps the unavailable copy.

- **Microphone** / **Speaker**: side-by-side `Select`s. First item "System default" (`""`); options
  are the device name with " (default)" for the default device. A saved ID not in the list adds
  "Unavailable device — select another" (or "Loading devices…" before first load). Hints: "Applies
  the next time you turn the microphone on." (input), "Applies to the next voice reply." (output).
  Device-list errors: `ErrorNotice` (`audio.devices`, explanation, optional `Details`, `Retry`
  reloads devices only); changes queue the debounced save.
- **Microphone level**: label "Microphone level" + meter (`role="meter"`, `aria-labelledby`,
  `aria-valuemin=0`, `aria-valuemax=100`, `aria-valuenow=<rounded level × 100>`), filled by
  `voice.micLevel` with a 100 ms transition. Hint "Microphone is picking up sound." above 3%, else
  "Speak to test the microphone." (or "Microphone test is unavailable."). A monitor/start error
  replaces the hint with `ErrorNotice` (`audio.monitor`, explanation + optional `Details`); `Retry`
  restarts the monitor only while audio is usable; the meter dims while the error shows.
- **Output volume**: label "Output volume" + numeric `N%`; `Slider` 0–100% mapped to
  `playbackVolume` 0..1, step 1; applies live through `SetVoiceVolume` and persists via debounced
  save; hint "Applies to playback immediately and is saved automatically." (or "Live playback is
  unavailable in this build; the value is still saved." when `available=false`). Live failure shows a
  local `ErrorNotice` (`audio.volume`, explanation + optional `Details`); `Retry` repeats the live
  call with the current value when voice is available; stale attempts ignore older results.
- **Monitor lifecycle**: loads devices on mount; once loaded, audio usable and committed `Microphone`
  on, starts the monitor. Changing input or Retry restarts it (start supersedes the previous monitor;
  no stop→start race). Leaving, audio unusable or `Microphone` off stops it. During active capture
  the backend publishes the level from that stream (monitor records only device/tap intent); outside
  capture the monitor opens its own capture stream so an OS microphone-in-use indicator may appear;
  the meter is best-effort, not replayed after reconnect. Without voice bindings devices report
  unavailable. The meter subscribes locally, not at `App` level
  ([voice.md](voice.md#devices-monitor-and-playback)).

## Voice tab

Three cards; invalid fields show the Voice-tab dot and footer "Fix invalid fields to save".

**Voice controls** — "Independent switches for voice input and spoken replies.":

- **Microphone**: `Switch` `microphoneEnabled` (default on), hint "For voice input. When off, the
  microphone button and input level meter are removed." Turning it off immediately stops an active or
  connecting capture without waiting for the save; the Audio-tab input select and meter are disabled
  with `Microphone is off in Settings → Voice.` (speaker/output stay usable). Flush immediately; a
  failed save stays visible and retryable in the footer; committed values patch on a successful write
  even if the refresh fails.
- **Lily's voice**: `Switch` `lilyVoiceEnabled` (default on), hint "For speaking replies aloud. Voice
  input keeps working when off." Turning it off immediately stops current playback when
  `playbackMessageId` is set; later replies are silent turns (streamed and persisted without
  TTS/playback), and re-enabling does not resurrect a muted turn. Both switches stay editable even
  when the voice backend is unavailable. Both off gives a plain text UI; technical unavailability is
  distinct from user disable.

**Speech** — "Speech recognition and speech synthesis. Changes apply to the next voice turn.":

- **STT profile** / **TTS profile**: side-by-side `Select`s over `type: "stt"` / `"tts"` profiles,
  `model || id` with endpoint suffix; first item "None (not selected)" → empty id; empty lists show
  "No profiles configured — open Engine profiles" with the tab link.
- **TTS voice**: free-text `ttsVoice` (placeholder "Engine default", max 100 characters, "At most 100
  characters"; hint "Free-text voice name for the TTS provider; leave empty to use the engine or
  profile default."). No provider voice list yet.
- **Phrase length limit**: `Slider` `ttsPhraseLimitRunes` (label "Phrase length limit", min 20, max
  1000, step 10, default 120) with live readout `<N> characters`; hint "Soft limit: Lily waits until
  at least this many characters of a reply are buffered, then speaks up to the next sentence
  boundary. Lower speaks sooner in shorter phrases; higher gives longer phrases with more delay.
  Applies from the next reply." with `aria-describedby`. Auto-saves; an in-flight reply keeps its
  splitter ([ADR-0018 TTS phrase length limit](../decisions/0018-tts-phrase-limit.md)).

**Noise suppression** — "Reduces background noise and Lily's residual echo on the microphone input.
Changes apply live.":

- **Noise suppression**: `Switch` `noiseSuppression` (default on), hint "Suppresses background noise
  and Lily's residual echo from the microphone."; below it `Slider` "Noise suppression level"
  (`noiseSuppressionDb`, 0–40 dB, step 1, default 15) showing `<db> dB`, disabled while the switch is
  off, hint "Maximum attenuation 0–40 dB; higher values suppress more but may make interrupting
  harder.". Only these two controls exist (no Auto mode, filter/guard or barge-in threshold tuning);
  they auto-save and apply live; switch off leaves linear echo cancellation running.

## Advanced tab

Two cards; invalid generation parameters or custom prompts light the Advanced dot and footer "Fix
invalid fields to save". Generation parameters and Model fields save as one grouped write.

**Generation parameters** — "Leave a field empty to keep the parameter unset (null) and use the
backend default; 0 is an explicit value." Values are edited as strings in a two-column grid; empty →
`null`, `0` explicit. `GetSettings` returns materialized defaults, so fields show numbers on load;
only `seed` is nullable (`""` when null).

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

Live validation: "Enter a number", "Whole number required", "Number is too large", "Minimum N",
"Maximum N", "At most 4 sequences", and the context limit (materialized default `2048` when Max
tokens is empty). Invalid fields get `aria-invalid` and replace their hint via `aria-describedby`;
footer "Fix invalid fields to save"; Advanced dot; context-window failures are also cued on Model.

**Interruptions** — "Voice barge-in and the optional decision model that handles interruptions.":

- **Voice barge-in (hands-free)**: `Switch` `bargeIn` (default on for fresh and legacy-missing
  settings; explicit saved `false` honored), hint "Lets you interrupt Lily while she is speaking —
  works with speakers or headphones. Lily cancels her own voice from the microphone; turn off for
  half-duplex if she still interrupts herself. A headset's hardware mute switch isn't visible to
  Lily, so barge-in cannot work while muted.". Echo cancellation is always on with the microphone and
  has no off switch ([ADR-0013 echo cancellation](../decisions/0013-echo-cancellation.md)). No new
  interruption preference exists; interrupting Lily counts as a new message. Default barge-in on is
  implemented by item 64 (item 55); P3/P6 hardware acceptance is pending with the other echo gates
  ([voice.md](voice.md#limitations-and-pending-gates)).
- **Decision model (interruption arbiter)**: `Select` over `type: "decision"` profiles only; first
  item "None (treat interruption as a new message)". Helper: "Optional decision model that picks
  yield, continue or retort when you speak during playback; retort replies are written by the main
  LLM with the retort prompt under “Decision and retort prompts”. With barge-in on and no Decision
  model selected, Lily stops speaking and treats what you say as a new message. Used when voice
  barge-in is on.". Empty list → "open Engine profiles".
- **Decision and retort prompts**: `Collapsible` (collapsed by default; open state local, survives
  tab switches), trigger is a full-width outline button with the label and a chevron. An invalid
  custom prompt while closed shows "One of the custom prompts is invalid." and a "Review prompts"
  link beside the trigger; the link opens the disclosure and focuses the offending textarea (decision
  first, else retort), and the trigger is described by the invalid text. Expanded:
  - **Built-in decision prompt**: read-only scrollable `<pre>` showing `arbiterDefaultPrompt`
    (fallback "Built-in prompt is provided by the backend.").
  - **Custom decision prompt (replaces built-in)**: `Textarea` `arbiterSystemPrompt` (placeholder
    "Leave empty to use the built-in prompt shown above", max 8000 characters, validation "At most
    8000 characters"), "Reset to default" (disabled when empty) setting `""`; hint "Outcome choices
    yield / continue / retort stay fixed; custom text replaces the built-in prompt. Only used when a
    decision model is selected.".
  - **Built-in retort prompt**: read-only `<pre>` showing `arbiterRetortDefaultPrompt` (fallback
    "Built-in retort prompt is provided by the backend.").
  - **Custom retort prompt (appended to the main LLM system prompt for retort replies)**: `Textarea`
    `arbiterRetortPrompt` (same rule/placeholder), "Reset to default"; hint "Used only for retort
    replies; yield replies use no instruction and continue replies are queued. The prompt is
    transient and is not stored in the conversation.".

## Engine profiles tab

Title "Engine profiles", description "Configure LLM, STT, TTS and decision engines and their API
keys. Profiles and keys apply to the next message or voice turn.", header "Add profile".

- **Groups**: "LLM profiles", "STT profiles", "TTS profiles", "Decision profiles" (empty "No <kind>
  profiles yet."). Row: `id`, secret badge (`Key: env|.env|keyring|none`; tooltip `Key <ref>:
  <source label> (stored in keyring)` or without that suffix), engine display name/id, endpoint,
  model, derived key name (`LILY_<TYPE>_<ID>`), Edit and Delete. Delete uses inline confirmation
  ("Delete this profile? Delete / Cancel"), also while the edit dialog is available; a delete or "in
  use" error (`ErrProfileInUse`) shows `ErrorNotice` (`profiles.delete`, explanation + action, native
  `Details`, no `Retry`) under the confirmation, which stays with the profile; Delete remains to
  repeat. Successful delete also removes its derived keyring credential in Go (best effort; env/`.env`
  entries stay). Loading "Loading profiles…"; load/reload failure shows `ErrorNotice`
  (`profiles.load`, explanation + action, native `Details`, `Retry` reloading profiles only), with or
  without an existing snapshot.
- **Add profile stays inline** (item 46): opens the `ProfileForm` at the bottom of the card (header
  "New profile", "Cancel", "Close profile form"). A successful create transitions the saved profile
  into the edit dialog with "Profile saved." as initial status (create form closes). While a save or
  key operation is pending, row actions and Add are disabled.
- **Edit profile opens a modal dialog** (item 46): controlled Radix `Dialog` in the main window,
  titled "Edit profile: <id>", description "Update connection, parameters and API key. Type and ID
  cannot be changed after creation.", close `aria-label` "Close profile dialog", content `max-w-2xl`
  with a scrollable body; Type and ID stay locked. Outside pointer/interaction dismissal is
  prevented; `Cancel`/`Close`, the header close button and Esc close only when no save or key
  operation is pending; while pending Esc is prevented, close/cancel disabled, duplicate submits
  ignored. `Close`/`Cancel` discards only unsaved profile fields; API-key `Set`/`Replace` and `Clear`
  are immediate, persisted operations independent of the dialog and not reverted by `Cancel`/`Close`
  (the key section states this). A post-save reload error stays local: `ErrorNotice`
  (`profiles.load`, explanation + action, native `Details`, `Retry` rerunning the profiles reload
  only); it never resubmits the save, closes the dialog or discards input. An edit save keeps the
  dialog open showing "Profile saved."; snapshot sync updates only after a successful reload and
  prevents stale snapshots overwriting the saved selection; a save completion for a closed or other
  selected profile is ignored. Focus is trapped and restored to the Edit trigger (or `Add profile`
  when gone).
- **Profile form** (shared by inline create and edit dialog): Type select (LLM/STT/TTS/Decision;
  disabled in edit, hint "Type and ID cannot be changed after creation."), Profile ID (unique per
  type; pattern `^[A-Za-z0-9][A-Za-z0-9_-]{0,63}$`), Engine select from that type's descriptors
  (hint "DisplayName (id): description"; unregistered saved engine shows `<engine> (not
  registered)`), Endpoint, Model, read-only key-name section, API key section, then engine
  parameters. There is **no Secret reference input**: the key name derives from type/id and shows
  read-only (`LILY_<TYPE>_<ID>`; key section appears once the id is valid). Unknown descriptor keeps
  existing parameters and shows `Engine descriptor unavailable for "<engine>"; existing parameters
  are preserved and saving is disabled.` (edit) or `Engine descriptor unavailable for "<engine>";
  select a registered engine.` (create), Save/Create disabled. Buttons "Create profile"/"Save
  profile" (and `Cancel` in create / `Close` in edit); form aria-label "New profile" or "Edit
  profile <id>". Decision placeholders like `https://openrouter.ai/api/v1`, model
  `typesafe/jev-1.14`. "Profile saved." on success. A create/update failure (including backend
  validation or derived-reference collisions) shows `ErrorNotice` (`profiles.save`, explanation +
  action, native `Details` when present, no `Retry` — Save/Create remains); form input stays and
  editing a field clears the notice. Client/field validation stays inline without `ErrorNotice`.
- **Engine parameters** (from `EngineDescriptor.params` when non-empty): string/number/integer inputs
  (min/max/step from the spec, integer step 1), boolean `Switch` (schema default `false`, no
  tri-state, sent explicitly as `true`/`false`), enum `Select` (optional empty item `Default
  (<value>)` when the schema has a default, else `Not set`), required `*`, help text, live
  validation ("Required", "Enter a number", "Whole number required", "Number is too large", "Minimum
  N", "Maximum N", "Unsupported value"); defaults prefill from the schema; backend validates final
  values. Optional price params (USD; `price_input_per_mtok`/`price_output_per_mtok` for
  LLM/decision, cached/cache-write for LLM, `price_per_minute` for STT, `price_per_mchar` for TTS)
  are optional number fields (min 0, no default, prefilled empty) with help "Leave empty if you do
  not know the price; unpriced calls show no cost." / "Optional; empty = same as input price.";
  empty stays omitted on save (unpriced), `0` saves as free.
- **API key (write-only)**: derived key name read-only; password input (placeholder "New value for
  <ref>") with Set/Replace and Clear; helper "Write-only value, never shown again after saving.
  Stored under the key name `<ref>`."; shown in create mode once the derived name is valid. Status
  pill: "From environment", "From .env", "Stored in keyring", "Not set". Keyring unavailable
  (snapshot-level `keyringAvailable` probe, works on a fresh install with zero profiles): notice
  "Keyring is unavailable; the key is read from environment or .env only." with controls disabled.
  When env/`.env` provides the key: notice that it overrides the keyring and saving here will not
  change the effective key while `<ref>` is set externally. The key section states "Set and Clear
  apply immediately and are not reverted by Cancel or Close; only unsaved profile fields are
  discarded.". Inline "Key stored."/"Key cleared."; set/clear failure shows a local `ErrorNotice`
  (`secret.set`/`secret.clear`, explanation + action, native `Details` when present); `Retry` appears
  only while the repeat is still meaningful and controls are enabled (for set the password input has
  a value; for clear the key is still `keyringStored`). While a key operation is pending the input and
  buttons are disabled, the form shows "Key operation in progress…" when locked, and profile/dialog
  dismissal and saves are blocked. Set/Replace disabled for an empty value, Clear disabled unless
  `keyringStored`; input clears after save; the key value is never shown. Old generic names
  (`OPENAI_API_KEY`, `OPENROUTER_API_KEY`) are not read for profiles; keys are entered per profile or
  set under the derived env/`.env` name.

## Accessibility

- Shared baseline: [ui-ux.md](ui-ux.md#accessibility-baseline). Specific: invalid Voice/Advanced
  triggers carry sr-only "(has validation errors)"; footer `role="status" aria-live="polite"` with
  failure notice `role="none"`; params/`ttsVoice` use `aria-invalid`/`aria-describedby` and replace
  their hint; Model cue uses `aria-describedby`; device selects use `Label htmlFor`; meter is
  `role="meter"` with `aria-labelledby` and `aria-valuemin/max/now`; `Slider` forwards
  `aria-describedby`; voice switches have `Label htmlFor` + `aria-describedby`; mini-meters are
  `aria-hidden`.
- Prompt disclosure uses a `Collapsible` button (chevron `aria-hidden`); a closed invalid disclosure
  is described by its note, and "Review prompts" opens it and focuses the offending textarea. Native
  controls in focus order; the edit dialog traps focus and restores it to Edit (or Add profile);
  pending save/secret operations disable dismissal and prevent Esc.

## Limitations and pending gates

- No provider TTS voice list (`ttsVoice` is free text). No migration from legacy `config.json` engine
  sections: profiles live in `profiles.json`; legacy keys are ignored.
- Changes apply to the next message or voice turn (arbiter config to the next barge-in attempt);
  exceptions: voice capabilities immediately (reconciled after committed write; off gestures stop
  capture/playback immediately), volume immediately, `bargeIn` to the next frame/speech decision,
  input device to the next microphone-on intent, output device to the next playback stream, phrase
  limit from the next reply.
- Context window: the profile form prefills schema default `16384` only for a new profile, keeps an
  absent stored value empty when editing, and omits empty numeric fields on save. A window smaller
  than system prompt + new message fails the turn with `ErrContextBudgetExhausted` before any model
  call; `maxTokens` above a quarter of the window is blocked with "At most N (a quarter of the
  W-token context window)".
- No arbiter profile by default: speech during `speaking` yields immediately; deleting the selected
  profile is blocked while in use.
- Browser mock fakes audio devices, automatic capture levels, permission enforcement, a simulated
  ~100 ms microphone monitor stream and `preserveThinking`, and seeds `openai-main` (default) and
  `openai-fast` LLM profiles for the composer selector; `lily.settings.mockSaveError=1` covers failed
  capability saves (immediate off gestures still stop mock capture/playback) and failed selector
  writes; `lily.settings.mockRefreshError=1` covers the refresh-only failure path.
- UI copy is English only; Russian localization accepted, feature doc only (item 47,
  [localization](../features/localization.md)).
- No `Small model` selector yet: new conversations keep "New conversation" until item 62 ships;
  manual rename is implemented separately (item 56).
- Item 61 residual: per-message reply `Retry` remains item 43 work; all settings and profile surfaces
  use the shared `ErrorNotice` policy, and field/client validation stays inline.
- Planned but not implemented: `Small model` selector (item 62) and message queue/localization (items
  42/47/59). Default barge-in on (item 55, implemented by item 64) honors an explicit saved `false`;
  P3/P6 hardware acceptance remains pending. Voice capability toggles (items 48, 54) and the composer
  global LLM profile selector with Settings integration (item 63) are implemented.

## Verification and pending gates

- Rules rely on `frontend/src/features/settings/**` and settings/profile/voice stores; `node:test`
  covers `settingsSave`, `profileSwitch`, `llmProfileSelector`, `settingsDraft`, `defaultModelGroup`,
  `settingsValidation` and `profileDialog`; voice/Audio gating is covered under
  [voice.md](voice.md#verification-and-pending-gates). Other helpers and component tests are pending
  (Vitest planned, [testing.md](../standards/testing.md)).

## References

- [settings-contracts.md](../architecture/settings-contracts.md);
  [frontend-state.md](../standards/frontend-state.md) — retry and concurrent edits
- [ADR-0009 profiles and secrets](../decisions/0009-profiles-and-secrets.md),
  [ADR-0014 LLM context budget](../decisions/0014-llm-context-budget.md),
  [ADR-0015 audio devices and mic monitor](../decisions/0015-audio-devices-and-mic-monitor.md),
  [ADR-0018 TTS phrase length limit](../decisions/0018-tts-phrase-limit.md),
  [ADR-0026 independent voice capabilities, playback suppression and conversational
  metering](../decisions/0026-voice-capabilities-playback-suppression-and-metering.md)
- [ui-ux.md](ui-ux.md), [voice.md](voice.md), [chat.md](chat.md);
  [product-decisions.md](../product-decisions.md) — items 37, 45–48, 53–56, 58, 60–64
