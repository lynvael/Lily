# Settings

Status: Current
Scope: settings screen — tabs, auto-save feedback, Model/Audio/Voice/Advanced/Tools/MCP/
Integrations/Instructions/Engine profiles tabs, voice panel slot, parameter forms, built-in tool
list, MCP trust/switches, ordered instructions, profile edit dialog and write-only secrets.
Validation/updates: [settings-contracts.md](../architecture/settings-contracts.md);
retry/concurrency: [frontend-state.md](../standards/frontend-state.md); shared UX:
[ui-ux.md](ui-ux.md); voice: [voice.md](voice.md); chat: [chat.md](chat.md#composer);
MCP and instruction decisions: [ADR-0029](../decisions/0029-mcp-tools-and-system-instructions.md).

## Layout and tabs

- Scrollable centered column with the voice panel (`bottomPanel`, [voice.md](voice.md#voice-panel))
  above a sticky status footer on every tab, outside the scrolling content, including loading and
  `settings.load` error branches. Header "Settings" with subtitle that changes save automatically
  and apply to the next message or voice turn.
- Tabs: **Model**, **Audio**, **Voice**, **Advanced**, **Tools**, **MCP**, **Integrations**,
  **Instructions**, **Engine profiles** (default `model`). Audio, Voice and Advanced show a
  destructive dot + sr-only "(has validation errors)" while invalid; Model has no dot (no local
  validation) but cues the Advanced quarter-window rule. An empty LLM profile is valid (a fresh
  install has no error state). Tools, MCP, Integrations and Instructions have their own inline
  notices and controls, no footer validation dot.
- Validation ownership: generation parameters and custom arbiter prompts → Advanced; `ttsVoice`
  → Voice; `fragmentSilenceMs`/`sendSilenceMs` → Audio; Max tokens' context-window limit →
  Advanced, cued on Model. Generation parameters and the Decision model moved from Model/Voice to
  Advanced (item 45); the global tool switch, MCP and instructions apply independently with
  immediate persistence (item 67).
- Auto-save: 300 ms after the last change (no Save button), except the two voice capability
  switches (immediate flush); the global tool switch, profile create/edit/delete, secret
  set/clear, MCP actions and instruction mutations are immediate with inline statuses/notices.
  Chat's global LLM profile
  selector shares the serialized queue with an immediate grouped default-model write; Settings
  keeps its debounce. Model and Advanced send one complete grouped default-model write
  ([frontend-state.md](../standards/frontend-state.md#settings-draft-and-autosave)).
  Instructions and Engine profiles stay mounted so instruction forms and profile create forms or
  secret inputs survive tab switches; editing a profile opens a modal dialog.
- First load → centered spinner "Loading settings…"; load failure with no data → `settings.load`
  `ErrorNotice` (explanation + action, `Details` when a diagnostic exists, Retry) in a centered
  card. The sidebar has no conversation list and shows the same static background-generation
  marker on `Chat` while a reply generates (item 60, revised by item 66;
  [ui-ux.md](ui-ux.md#cross-screen-states)).
- All errors use the shared `ErrorNotice` policy (item 61;
  [ui-ux.md](ui-ux.md#errors-and-feedback)) with field validation inline. Retry repeats only the
  failed operation: `profiles.load` reload-only; none for `profiles.save`/`profiles.delete`
  (Save/Create or Delete remains); secret set/clear only while the input/key permits a meaningful
  repeat.

## Auto-save and footer

- Footer (polite status region): status left; outline Retry right whenever a write or post-write
  reload failed and no save is in progress (also after dismiss).
- Failed write/reload → `ErrorNotice` with `role="none"` inside the footer status region
  (`settings.save`/`settings.refresh`, explanation + action, native `Details`, Retry calling the
  save retry, dismiss). Dismiss hides only the diagnostic text: the footer keeps its fallback
  status and outline Retry until retry succeeds; dismissal never implies success.
- Priority: saving/pending → spinner + "Saving…" (failure notice hidden); failed write/reload →
  notice or fallback; invalid field → "Fix invalid fields to save"; saved → check icon + "Saved";
  else empty.
- Debounced edits save in serialized batches (latest wins), flush on leaving or unload; invalid
  values are not sent; the form re-syncs from re-read settings without overwriting edits made
  meanwhile. A failed save retries with the next edit; a failed reload retries by Retry alone (no
  writes resent). Queue rules:
  [frontend-state.md](../standards/frontend-state.md#settings-draft-and-autosave).
- Capability switches (`microphoneEnabled`, `lilyVoiceEnabled`) flush immediately; after a
  successful write committed values patch into the store even if the refresh fails. Immediate off
  gestures do not wait for persistence: Microphone off disables active/connecting/desired capture
  when voice is available; Lily's voice off stops current playback
  ([voice.md](voice.md#stop-playback)).

## Model tab

Card "Default model" keeps LLM profile, context window, preserve reasoning and system prompt;
Generation parameters moved to Advanced (item 45) and save in the same grouped payload.

- **LLM profile**: select ("LLM profile", placeholder "Select a profile") showing
  `profile.model || profile.id` with endpoint as muted suffix; empty list shows "No profiles
  configured — " + inline link "open Engine profiles". A setup wizard is deferred (item 53).
  During a pending composer switch, Model shows the effective pending profile and edits carry
  the pending target; an explicit Settings choice (previous committed or a third profile) takes
  precedence and saves without silent rewrite.
- **Small model** (withdrawn as a conversation-title feature by item 66): no selector exists and
  there is no conversation title object; a future auxiliary-model setting is a separate decision
  ([small-model](../features/small-model.md)).
- **Context window** (read-only): label "Context window", noting it is set on the LLM profile
  (`context_window`) and history is trimmed to fit; shows `${window} tokens` or "Not set —
  dialogue history is not trimmed", plus "Open Engine profiles". Reads the selected profile's
  stored value. When Max tokens in Advanced violates the quarter-window rule it shows the error
  and "Fix Max tokens in Advanced" (switches to Advanced, focuses and scrolls Max tokens; same
  validation including materialized `2048`, no Model dot).
- **Preserve reasoning**: switch (default on), hint explains saved reasoning is sent back in the
  dialogue history and applies from the next reply, with `aria-describedby`; 300 ms debounced
  save; the current reply's own tool-loop round reasoning is always sent.
- **System prompt**: textarea (4 rows), placeholder "Define how Lily should behave…"; the
  Instructions tab appends ordered enabled instructions after it without changing this field.

## Audio tab

Single card "Audio devices" for microphone/speaker selection, input level test, microphone
sensitivity, output volume and dictation pauses. When voice is loaded and unusable (`available=false` or device probe unavailable): muted
unavailable line, selectors and meter disabled, meter hint "Microphone test is unavailable.".
When Microphone is off, the microphone select and meter are disabled with reason `Microphone is
off in Settings → Voice.` (also the meter hint) and the monitor is suppressed; speaker
selection and output volume stay usable; a permitted but unavailable backend keeps the
unavailable copy.

- **Microphone** / **Speaker**: side-by-side selects. First item "System default" (`""`);
  options are the device name with " (default)" for the default device. A saved ID not in the
  list adds "Unavailable device — select another" (or a loading placeholder before first load).
  Hints say input applies the next time the microphone turns on and output applies to the next
  voice reply. Device-list errors: `audio.devices` `ErrorNotice` (optional `Details`, Retry
  reloads devices only); changes queue the debounced save.
- **Microphone level**: a `role="meter"` (labelled, 0–100 value = rounded level × 100) fed by
  `voice.micLevel` with a 100 ms transition. Hint says the microphone is picking up sound above
  3%, else asks the user to speak to test it (or the unavailable stub). A monitor/start error
  replaces the hint with `audio.monitor` `ErrorNotice` (optional `Details`); Retry restarts the
  monitor only while audio is usable; the meter dims while the error shows.
- **Microphone sensitivity** ([ADR-0038](../decisions/0038-manual-microphone-sensitivity.md)):
  slider `micSensitivityDb` ("Microphone sensitivity", −80..0 dBFS, step 1, default −50 dBFS)
  with a `<n> dBFS` readout and aria-hidden endpoint labels; the hint says it only affects when
  speech starts, lower values pick up quieter voices and 0 dBFS is full scale. It auto-saves
  with the 300 ms debounce and applies live to the next speech start without restarting
  capture. On the same scale an input meter shows the live final-input dBFS (highest frame
  since the last tick, rounded; "No input data" when absent) and a threshold marker at the
  slider value; a raw input (standalone monitor outside capture, AEC bypass or no AEC) is
  labelled "Raw input preview". Like the level test it dims and hides the input reading when audio is
  unavailable, Microphone is off or a monitor error shows (the error notice sits with the
  level test); the sensitivity control adds no stream and does not enable voice capture.
- **Output volume**: label + numeric `N%`; slider 0–100% mapped to `playbackVolume` 0..1, step 1;
  applies live through `SetVoiceVolume` and persists via debounced save; hint notes immediate
  playback and automatic save (or that live playback is unavailable in this build while the
  value still saves). Live failure shows `audio.volume` `ErrorNotice` (optional `Details`); Retry
  repeats the live call with the current value when voice is available; stale attempts ignore
  older results.
- **Dictation pauses**: section with two integer millisecond inputs: "Fragment pause (ms)"
  (`fragmentSilenceMs`, default 200, 1..10000) and "Send pause (ms)" (`sendSilenceMs`, default
  2500, 1..60000), with hints that both are measured from the end of speech, a fragment is
  recognized after the fragment pause, the whole draft is sent after the send pause, renewed
  speech restarts the countdown and keeps earlier fragments, and pending recognition finishes
  before sending. Validation rejects non-integers/out-of-range values (`Enter a whole number of
  milliseconds (1 or more)` / `At most N ms`) and send below fragment (`Must be at least the
  fragment pause (N ms)`); errors are inline, replace the hint, and light the Audio tab dot
  instead of saving. Valid edits auto-save with the 300 ms debounce; an invalid pair queues
  nothing, and fixing the other field persists both valid values. Values apply from the next
  draft; an active draft keeps its frozen pauses.
- **Monitor lifecycle**: loads devices on mount; once loaded, audio usable and committed
  Microphone on, starts the monitor. Changing input or Retry restarts it (start supersedes the
  previous monitor; no stop→start race). Leaving, audio unusable or Microphone off stops it.
  During active capture the backend publishes the level from that stream (monitor records only
  device/tap intent); outside capture the monitor opens its own capture stream so an OS
  microphone-in-use indicator may appear; the meter is best-effort, not replayed after reconnect.
  Without voice bindings devices report unavailable. The meter subscribes locally, not at app
  level ([voice.md](voice.md#devices-monitor-and-playback)).

## Voice tab

Three cards; invalid fields show the Voice-tab dot and footer "Fix invalid fields to save".

**Voice controls** — "Independent switches for voice input and spoken replies.":

- **Microphone**: switch `microphoneEnabled` (default on), hint that when off the microphone
  button and input level meter are removed. Turning it off immediately stops active or connecting
  capture without waiting for the save; the Audio-tab input select and meter are disabled with
  `Microphone is off in Settings → Voice.` (speaker/output stay usable). Flush immediately; a
  failed save stays visible and retryable in the footer; committed values patch on a successful
  write even if the refresh fails.
- **Lily's voice**: switch `lilyVoiceEnabled` (default on), hint that voice input keeps working
  when off. Turning it off immediately stops current playback when `playbackMessageId` is set;
  later replies are silent turns (streamed and persisted without TTS/playback), and re-enabling
  does not resurrect a muted turn. Both switches stay editable even when the voice backend is
  unavailable. Both off gives a plain text UI; technical unavailability is distinct from user
  disable.

**Speech** — "Speech recognition and speech synthesis. Changes apply to the next voice turn.":

- **STT profile** / **TTS profile**: side-by-side selects over STT/TTS profiles, `model || id`
  with endpoint suffix; first item "None (not selected)" → empty id; empty lists show "No
  profiles configured — open Engine profiles" with the tab link.
- **TTS voice**: free-text `ttsVoice` (placeholder "Engine default", max 100 characters); hint
  says it is the free-text voice name for the TTS provider and empty uses the engine/profile
  default. No provider voice list yet.
- **Phrase length limit**: slider `ttsPhraseLimitRunes` (label "Phrase length limit", min 20, max
  1000, step 10, default 120) with live `<N> characters` readout; soft limit waits until that
  many characters of a reply are buffered, then speaks to the next sentence boundary (lower
  speaks sooner in shorter phrases, higher gives longer phrases with more delay; applies from
  the next reply) with `aria-describedby`. Auto-saves; an in-flight reply keeps its splitter
  ([ADR-0018 TTS phrase length limit](../decisions/0018-tts-phrase-limit.md)).

**Noise suppression** — "Reduces background noise and Lily's residual echo on the microphone
input. Changes apply live.":

- **Noise suppression**: switch `noiseSuppression` (default on) with hint that it suppresses
  background noise and Lily's residual echo; slider "Noise suppression level"
  (`noiseSuppressionDb`, 0–40 dB, step 1, default 15) showing `<db> dB`, disabled while the
  switch is off, hint that higher values suppress more but may make interrupting harder. Only
  these two controls exist (no Auto mode, filter/guard or barge-in threshold tuning); they
  auto-save and apply live; switch off leaves linear echo cancellation running.

## Advanced tab

Two cards; invalid generation parameters or custom prompts light the Advanced dot and footer "Fix
invalid fields to save". Generation parameters and Model fields save as one grouped write.

**Generation parameters** — empty keeps a parameter unset (null, backend default); 0 is explicit.
Values are edited as strings in a two-column grid; Settings load materialized defaults so fields
show numbers on load; only `seed` is nullable (`""` when null).

| Field | Rule | Hint / key error |
|---|---|---|
| Temperature | 0…2 | "0 — precise, 2 — creative" |
| Top P | (0…1] | "Probability mass of tokens"; "Value must be greater than 0" |
| Top K | integer ≥ 0 | "0 — no limit" |
| Max tokens | integer ≥ 1; with a context window also `≤ floor(window / 4)` | "Reply length limit"; "At most N (a quarter of the W-token context window)" |
| Presence penalty | −2…2 | "Penalty for topics already mentioned" |
| Frequency penalty | −2…2 | "Penalty for frequent repetitions" |
| Seed | integer | "Reproducible replies" |
| Stop sequences | comma-separated, ≤ 4 | placeholder "For example: STOP, END"; "Stops generation on substrings, comma-separated (up to 4)." |

Live validation covers non-numbers, whole numbers, size, minimum/maximum, sequence count and the
context limit (materialized default `2048` when Max tokens is empty). Invalid fields get
`aria-invalid` and replace their hint via `aria-describedby`; footer "Fix invalid fields to
save"; Advanced dot; context failures also cued on Model.

**Interruptions** — "Voice barge-in and the optional decision model that handles interruptions.":

- **Voice barge-in (hands-free)**: switch `bargeIn` (default on for fresh and legacy-missing
  settings; explicit saved `false` honored), hint that it works with speakers or headphones,
  echo cancels Lily's own voice, off gives half-duplex during any active reply (including
  thinking) if she still interrupts herself, and a headset hardware mute switch is invisible.
  Turning it off mid-interruption recovers accepted input as a not-auto-sent draft and leaves the
  reply running. Echo cancellation is always on with the microphone
  and has no off switch ([ADR-0013 echo cancellation](../decisions/0013-echo-cancellation.md)).
  No new interruption preference exists; without a selected Decision model interrupting Lily
  stops the reply and treats speech as a new message. Default barge-in on is item 55,
  implemented by item 64; P3/P6 hardware acceptance is pending
  ([voice.md](voice.md#limitations-and-pending-gates)).
- **Decision model (interruption arbiter)**: select over decision profiles only; first item
  "None (treat interruption as a new message)". Helper explains the optional arbiter picks
  yield/continue/retort/silence during thinking or playback; silence stops the current reply,
  keeps pending queued drafts and the current combined draft without a new reply, and returns to
  listening; retort replies come from the main LLM with the retort prompt; with barge-in on and
  no Decision model Lily stops speaking and treats speech as a new message. Empty list → "open
  Engine profiles".
- **Decision and retort prompts**: collapsible (collapsed by default; open state local, survives
  tab switches), trigger is a full-width outline button with label and chevron. An invalid custom
  prompt while closed shows "One of the custom prompts is invalid." and "Review prompts" beside
  the trigger; the link opens the disclosure and focuses the offending textarea (decision first,
  else retort); the trigger is described by the invalid text. Expanded:
  - **Built-in decision prompt**: read-only scrollable block (backend-provided fallback).
  - **Custom decision prompt (replaces built-in)**: `arbiterSystemPrompt` textarea (placeholder
    says leave empty to use the built-in prompt above, max 8000 characters), "Reset to default"
    (disabled when empty) setting `""`; hint notes outcome choices yield / continue / retort /
    silence stay fixed, custom text replaces the built-in prompt, and it is only used when a
    decision model is selected.
  - **Built-in retort prompt**: read-only scrollable block (backend-provided fallback).
  - **Custom retort prompt (appended to the main LLM system prompt for retort replies)**:
    `arbiterRetortPrompt` textarea (same rule/placeholder), "Reset to default"; hint notes it is
    used only for retort replies, yield and silence outcomes use no instruction and continue
    replies are queued, and the prompt is transient and not stored in the dialogue.

## Tools tab

Card "Tools" presents Lily's built-in tools and the master switch. It loads the committed
neutral tool switch through `ToolsService` independently of the MCP snapshot; changes apply to
the next reply.

- **Global switch**: "Enable all tools" is the master switch for all Lily tools, including
  built-in tools and configured MCP servers; individual server switches keep their saved values
  while it is off. It loads and saves independently of MCP load and acts on the next reply;
  disabling never re-enables a saved-off tool. Load failure shows `tools.load` with Retry
  reloading the committed switch only; a toggle failure shows `tools.toggle` as a dismissible
  local notice with the switch remaining available. A successful save triggers a separate MCP
  snapshot refresh; its failure is tracked on the MCP tab and never fails or reverts the Tools
  save.
- **Built-in tools**: the six built-in tools are listed with a display name, identifier and
  description: `datetime` (current local and UTC date and time, time zone, weekday and Unix
  timestamp), `read_file` (reads a UTF-8 text file inside Lily's workspace; secret-like files are
  excluded and content is limited to 64 KiB), `list_directory` (lists files and folders inside
  Lily's workspace without recursion; secret-like entries are excluded and results are limited to
  200 entries), `open_application` (opens an allowlisted desktop application without arguments:
  Notepad, Calculator, File Explorer, Paint or Settings; Lily chooses the launch target and the
  model supplies no executable path, command or arguments), `clipboard` (reads or writes plain
  text on the Windows system clipboard on demand without monitoring changes; a note states that
  clipboard text can be sent to the model provider and is stored in local chat history with the
  tool call and result) and `system_info` (safe system facts: operating system, architecture, CPU
  count, OS version and total memory). Built-in tools run with the user's permissions and have no
  individual permission switches. File tools are confined to Lily's workspace directory, and
  large results count against the context budget while stored tool artifacts clip at 16 KiB with
  a truncation flag. The list remains visible while the tool switch is loading or failed.

## MCP tab

Card "MCP servers" connects Model Context Protocol servers configured by hand in the `mcpServers`
section of `config.json`; changes apply to the next reply. The master switch lives on the Tools
tab and is loaded independently; this tab owns server/tool switches and trust. The card header
has an explicit "Reload configuration" action that re-reads only that
section; there is no file watcher. The snapshot is loaded on mount and polled while a server is
connecting and no error is shown; status changes are announced in a polite status line.

- **Permissions and safe review notice**: local stdio servers run their command with user
  permissions (not sandboxed) and remote HTTP servers receive network requests; an untrusted
  server does not start until the user reviews and confirms the exact configuration and
  fingerprint; tools newly exposed by a trusted server are enabled automatically and should be
  reviewed; env/header values and URL query strings/credentials are never displayed. The safe
  configuration rows show only command, arguments, environment key names, a URL without query/
  fragment/credentials, header key names and the fingerprint. Error text collapses control
  characters to single-line plain text.
- **Empty state**: no configured servers explains adding them to `mcpServers` in `config.json`
  and reloading.
- **Server card**: ID, type badge when known, status badge with text and icon (never colour
  only): invalid configuration, needs trust review, disabled, connecting, connected, connection
  failed; unknown future status renders a neutral fallback. Server configuration errors take
  precedence over connection errors. Pending server switches disable their control. A trusted
  failed server offers Reconnect; reconnect on a disabled/untrusted server is a no-op.
- **Trust panel**: shown while a valid server is untrusted. It explains the local/remote
  permission boundary, shows the safe configuration and fingerprint, and requires the user to
  check a review box for that exact fingerprint before "Trust and connect" is enabled; a stale
  fingerprint change resets the review. The button confirms trust and connects; trust failures
  show an inline notice and keep the server untrusted.
- **Tools list**: each tool shows title/name, description, ID, an enabled switch and
  available/not available state; empty lists explain the current server state (fix
  configuration, trust and connect, enable server, wait for connection, reconnect after error,
  or server reported no tools). Tool switch errors are inline and dismissible.
- **Errors**: load failure shows `mcp.load` with Retry reading the snapshot only; a snapshot
  reload/revocation error shows `mcp.reload`; action failures use `mcp.reload`, `mcp.toggle`,
  `mcp.trust`, `mcp.reconnect` or `mcp.tool` inline with the shared `ErrorNotice` policy (Retry is
  not offered for mutations; the action remains). Configuration load problems arrive as a
  snapshot error, not a rejected reload, and preserve working servers.

## Integrations tab

Card "Integrations" shows external apps and services Lily can connect to; integration controls
appear only when the backend supports them. The OpenCode entry is status-only and honest: it shows
"Not connected" with an icon and text, and states that OpenCode is not available in this build, is
planned as a future app tool with its own separate dialogue window, and has no integration backend
to connect to yet. There are no connection controls, inputs or switches until a real backend
exists ([opencode.md](../integrations/opencode.md)).

## Instructions tab

Card "Instructions" manages ordered named rules appended after the System prompt from the Model
tab; enabled instructions apply in order from the next reply and the System prompt field stays
unchanged. Edits save immediately with inline notices; the settings footer and validation dots
do not cover this card.

- **List**: numbered entries show name, enabled/disabled badge, content preview, move up/down
  controls (disabled at the ends), an enabled switch, Edit and Delete. Delete uses inline
  confirmation (Delete/Cancel). Empty state invites adding an instruction; the Add action is
  disabled at the maximum of 64 instructions.
- **Form**: inline create and edit forms carry Name, Content, an Enabled switch (default on) and
  Add/Save/Cancel. Validation mirrors backend trimming: name required and ≤100 characters,
  content required and ≤16384 UTF-8 bytes; errors are inline, associated with the fields and
  block submission; submitted server errors keep the input and show an inline `instructions.save`
  notice. While a mutation is pending, mutation controls and form submission are disabled.
- **Order and feedback**: move up/down saves a new complete order immediately and returns the
  updated list; a reorder failure shows an inline `instructions.reorder` notice. Toggle/delete
  failures attach to the affected row and can be dismissed. Successful create/edit/delete show a
  polite status note; toggle and reorder updates appear through the refreshed list. Load failure
  shows `instructions.load` with Retry reloading the list only.

## Engine profiles tab

Title "Engine profiles" for configuring LLM, STT, TTS and decision engines and their API keys;
profiles and keys apply to the next message or voice turn; header "Add profile".

- **Groups**: LLM, STT, TTS and Decision profile groups (empty "No <kind> profiles yet."). Row:
  `id`, secret badge (`Key: env|.env|keyring|none`, with a tooltip giving the key reference and
  source), engine display name/id, endpoint, model, derived key name (`LILY_<TYPE>_<ID>`), Edit
  and Delete. Delete uses inline confirmation
  ("Delete this profile? Delete / Cancel"), also while the edit dialog is available; a delete or
  in-use error shows `profiles.delete` `ErrorNotice` (optional `Details`, no Retry) under the
  confirmation, which stays with the profile; Delete remains to repeat. Successful delete also
  removes its derived keyring credential in Go (best effort; env/`.env` entries stay). Loading
  "Loading profiles…"; load/reload failure shows `profiles.load` `ErrorNotice` (optional
  `Details`, Retry reloading profiles only), with or without an existing snapshot.
- **Add profile stays inline** (item 46): opens the profile form at the bottom of the card
  ("New profile", Cancel/Close). A successful create transitions the saved profile into the edit
  dialog with "Profile saved." (create form closes). While a save or key operation is pending,
  row actions and Add are disabled.
- **Edit profile opens a modal dialog** (item 46): controlled Radix dialog in the main window,
  titled "Edit profile: <id>", noting type and ID cannot be changed after creation, with scrollable
  body, locked type/ID and an accessible name on the header close control. Outside
  pointer/interaction dismissal is prevented; Cancel/Close,
  header close and Esc close only when no save or key operation is pending; while pending Esc is
  prevented, close/cancel disabled, duplicate submits ignored. Close/Cancel discards only unsaved
  profile fields; API-key Set/Replace and Clear are immediate persisted operations independent of
  the dialog and not reverted by Cancel/Close (the key section states this). A post-save reload
  error stays local (`profiles.load` notice, optional `Details`, Retry rerunning profiles reload
  only); it never resubmits, closes the dialog or discards input. An edit save keeps the dialog
  open showing "Profile saved."; snapshot sync updates only after a successful reload and
  prevents stale snapshots overwriting the saved selection; a save completion for a closed or
  other selected profile is ignored. Focus is trapped and restored to the Edit trigger (or Add
  profile when gone).
- **Profile form** (shared by inline create and edit dialog): Type select (LLM/STT/TTS/Decision;
  disabled in edit), Profile ID (unique per type; pattern `^[A-Za-z0-9][A-Za-z0-9_-]{0,63}$`),
  Engine select from that type's descriptors (unregistered saved engine shows `<engine> (not
  registered)`), Endpoint, Model, read-only key-name section, API key section, then engine
  parameters. There is **no Secret reference input**: the key name derives from type/id and shows
  read-only (`LILY_<TYPE>_<ID>`; key section appears once the id is valid). Unknown descriptor
  keeps existing parameters with Save/Create disabled and an inline explanation. Buttons "Create
  profile"/"Save profile" (Cancel in create, Close in edit); form labelled "New profile" or
  "Edit profile <id>". Decision placeholders like `https://openrouter.ai/api/v1`, model
  `typesafe/jev-1.14`. "Profile saved." on success. A create/update failure (including backend
  validation or derived-reference collisions) shows `profiles.save` `ErrorNotice` (optional
  `Details`, no Retry — Save/Create remains); form input stays and editing a field clears the
  notice. Client/field validation stays inline.
- **Engine parameters** (from engine descriptor params when non-empty): string/number/integer
  inputs (min/max/step from the spec, integer step 1), boolean switch (schema default `false`,
  no tri-state, sent explicitly as `true`/`false`), enum select (optional empty item "Default
  (<value>)" when the schema has a default, else "Not set"), required marker, help text, live
  validation messages; defaults prefill from the schema; backend validates final values.
  Optional price params (USD; input/output per million tokens for LLM/decision, cached/cache-write
  for LLM, per minute for STT, per million characters for TTS) are optional number fields (min
  0, no default, prefilled empty) with help that empty means unknown price and shows no cost,
  and for output-style prices empty means same as input; empty stays omitted on save (unpriced),
  `0` saves as free.
- **API key (write-only)**: derived key name read-only; password input ("New value for <ref>")
  with Set/Replace and Clear; helper states the value is write-only and never shown again,
  stored under the key name; shown in create mode once the derived name is valid. Statuses:
  "From environment", "From .env", "Stored in keyring", "Not set". Keyring unavailable
  (snapshot-level `keyringAvailable` probe, works on a fresh install with zero profiles): notice
  that the key is read from environment or `.env` only, with controls disabled. When env/`.env`
  provides the key: notice that it overrides the keyring and saving here will not change the
  effective key while `<ref>` is set externally. The key section states Set and Clear apply
  immediately and are not reverted by Cancel or Close; only unsaved profile fields are
  discarded. Inline "Key stored."/"Key cleared."; set/clear failure shows local `ErrorNotice`
  (`secret.set`/`secret.clear`, optional `Details`); Retry appears only while the repeat is still
  meaningful and controls are enabled (for set the password input has a value; for clear the key
  is still keyring-stored). While a key operation is pending the input and buttons are disabled,
  the form shows "Key operation in progress…" when locked, and profile/dialog dismissal and saves
  are blocked. Set/Replace disabled for an empty value, Clear disabled unless keyring-stored;
  input clears after save; the key value is never shown. Old generic names (`OPENAI_API_KEY`,
  `OPENROUTER_API_KEY`) are not read for profiles; keys are entered per profile or set under the
  derived env/`.env` name.

## Accessibility

- Shared baseline: [ui-ux.md](ui-ux.md#accessibility-baseline). Specific: invalid Voice/Advanced
  triggers carry sr-only "(has validation errors)"; the footer is a `role="status"`
  `aria-live="polite"` region containing a `role="none"` failure notice; params/`ttsVoice` use
  `aria-invalid`/`aria-describedby` and replace their hint; Model cue uses `aria-describedby`;
  device selects use associated labels; meters are `role="meter"` with label and minimum,
  maximum and current value (the sensitivity input meter uses −80..0 dBFS and rounded dBFS
  value text); sliders forward `aria-describedby`; voice switches have associated labels +
  `aria-describedby`; mini-meters are `aria-hidden`.
- Prompt disclosure uses a collapsible button (hidden chevron); a closed invalid disclosure is
  described by its note, and "Review prompts" opens it and focuses the offending textarea. Native
  controls in focus order; the edit dialog traps focus and restores it to Edit (or Add profile);
  pending save/secret operations disable dismissal and prevent Esc.

## Limitations and pending gates

- No provider TTS voice list (`ttsVoice` is free text). No migration from legacy `config.json`
  engine sections: profiles live in `profiles.json`; legacy keys are ignored.
- Changes apply to the next message or voice turn (arbiter config to the next draft speech
  onset); exceptions: voice capabilities immediately (reconciled after committed write; off
  gestures stop capture/playback immediately), volume immediately, `bargeIn` to the next frame,
  dictation pauses from the next draft while an active draft keeps its frozen pauses, microphone
  sensitivity to the next speech start live, input device to the next microphone-on intent,
  output device to the next playback stream, phrase limit from the next reply.
- Microphone sensitivity distinguishes levels, not speakers: quiet starts may be missed and loud
  echo can still start speech; the initial threshold is a tuning starting point, not a hardware
  acceptance result.
- Context window: the profile form prefills schema default `16384` only for a new profile, keeps
  an absent stored value empty when editing, and omits empty numeric fields on save. A window
  too small for the effective system prompt (base prompt, enabled instructions, transient
  directive), offered tools and the new message fails the turn with `ErrContextBudgetExhausted`
  before any model call; tools are never dropped to make room
  ([ADR-0014](../decisions/0014-llm-context-budget.md),
  [ADR-0029](../decisions/0029-mcp-tools-and-system-instructions.md)); `maxTokens` above a
  quarter of the window is blocked with the quarter-window error.
- MCP servers are configured only by editing `mcpServers` in `config.json` and reloading
  manually; there is no add/edit server form, no file watcher, no OAuth flow, and env/header
  values are plaintext in that file only. Trust binds to the exact fingerprint; changes in
  command/args/env/URL/headers require re-confirmation. Skills and code mode do not exist.
- Instructions are plain settings for the next reply; they are not persisted in dialogue, not
  versioned per conversation, and text and voice share the same ordered list. MCP tools and
  instructions count against the context budget, so adding them can make a small-window turn
  fail before the request.
- Real third-party MCP servers (stdio and remote HTTP), native desktop UI smoke and real
  provider tokenization remain unverified; local tests cover configuration, trust, bindings,
  settings and pure frontend modules
  ([settings-contracts.md](../architecture/settings-contracts.md#verification-and-pending-gates)).
- Integrations is status-only: OpenCode is shown as not connected and not available with no
  controls until a real backend exists; it remains a future app tool with its own separate
  dialogue window ([opencode.md](../integrations/opencode.md)). Built-in tools are listed in
  Tools with the neutral settings-owned default-on global tool switch and no per-tool permission
  controls, so
  users cannot keep time queries enabled while denying clipboard access; tool arguments and
  results, including clipboard text and workspace content, can reach the model provider and
  persist in local conversation history, and revocation cannot recall disclosed data or undo a
  clipboard write or application launch ([ADR-0035](../decisions/0035-native-desktop-tools.md)).
- No arbiter profile by default: a ready draft during an active reply (thinking or speaking)
  yields immediately; deleting the selected profile is blocked while in use.
- Browser mock fakes audio devices, automatic capture levels, permission enforcement, a simulated
  microphone monitor stream and preserve-reasoning, seeds two LLM profiles for the composer
  selector, and seeds MCP servers/instructions with failure flags owned by
  [frontend.md](../standards/frontend.md#backend-selection-and-mock-parity). Device and voice
  behavior are target-free (no conversation ids).
- UI copy is English only; Russian localization accepted, feature doc only (item 47,
  [localization](../features/localization.md)).
- No `Small model` selector exists: conversation auto-titles and manual rename were withdrawn with
  the conversation object by item 66 ([ADR-0028](../decisions/0028-one-lily-one-history.md)).
- Item 61 residual: per-message reply Retry remains item 43 work; all settings and profile
  surfaces use the shared `ErrorNotice` policy, and field/client validation stays inline.
- Planned but not implemented: localization (item 47); future dead-code-free settings for tasks or
  memory are undecided. The old per-conversation message queue (42/59) is obsolete; a future
  single-dialogue queue is deferred without a timeline, and current sends stay rejected/unavailable
  while a reply is active. Default barge-in on honors an explicit saved `false`; P3/P6 hardware
  acceptance remains pending ([voice.md](voice.md#limitations-and-pending-gates)).

## Verification and pending gates

- Pure settings save, edit-profile, validation (including dictation delay bounds and
  cross-field ordering), profile-switch, selector, tools switch store,
  MCP state/display, built-in tool and integration catalog presentation and instruction
  validation/order logic is covered by the frontend Node test suite; voice/Audio
  gating and draft recovery are covered under
  [voice.md](voice.md#verification-and-pending-gates). Real third-party
  MCP servers, native desktop UI smoke and live provider token budgets remain manual/unverified
  ([settings-contracts.md](../architecture/settings-contracts.md#verification-and-pending-gates)).
  Remaining helpers and component tests are pending (Vitest planned,
  [testing.md](../standards/testing.md)).

## References

- [settings-contracts.md](../architecture/settings-contracts.md);
  [frontend-state.md](../standards/frontend-state.md) — retry and concurrent edits
- [ADR-0009 profiles and secrets](../decisions/0009-profiles-and-secrets.md),
  [ADR-0014 LLM context budget](../decisions/0014-llm-context-budget.md),
  [ADR-0015 audio devices and mic monitor](../decisions/0015-audio-devices-and-mic-monitor.md),
  [ADR-0018 TTS phrase length limit](../decisions/0018-tts-phrase-limit.md),
  [ADR-0026 independent voice capabilities, playback suppression and conversational
  metering](../decisions/0026-voice-capabilities-playback-suppression-and-metering.md),
  [ADR-0029 MCP tools and system instructions](../decisions/0029-mcp-tools-and-system-instructions.md),
  [ADR-0030 MCP supporting runtime](../decisions/0030-mcp-supporting-runtime.md),
  [ADR-0035 native desktop tools](../decisions/0035-native-desktop-tools.md),
  [ADR-0036 neutral global tool access](../decisions/0036-neutral-global-tool-access.md),
  [ADR-0037 tool pool package](../decisions/0037-toolpool-package.md),
  [ADR-0038 manual microphone sensitivity](../decisions/0038-manual-microphone-sensitivity.md),
  [ADR-0039 continuous voice draft](../decisions/0039-continuous-voice-draft.md)
- [ui-ux.md](ui-ux.md), [voice.md](voice.md), [chat.md](chat.md);
  [product-decisions.md](../product-decisions.md) — items 37, 45–48, 53–56, 58, 60–64, 67, 69
