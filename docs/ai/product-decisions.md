# Owner decisions

Status: Current.
Scope: owner-approved, excluded and deferred decisions by stable number (1–69; never reused).
Behavior, limits and verification live in the linked architecture, standards and design documents;
rationale and accepted trade-offs live in the linked ADRs. Pending gates:
[Pending gates and unverified items](#pending-gates-and-unverified-items).

Item numbers are stable and never reused. Each item states its current standing in plain words —
for example implemented, accepted for the future, planned, deferred, behavior kept, withdrawn or
superseded; these words describe the item and are not a closed taxonomy. Supersession is stated
in the superseding item and noted in the older item without rewriting its decision. No blocking
owner questions remain; open questions are indexed under pending gates. Evidence and consequences
of gates are owned by the linked topics; this register indexes them.

## Decisions 1–10: foundations and voice baseline

- **1 — VLLM: vision for the main model.** Future, not built: screen and webcam vision for the
  text-only main LLM through a future `vision` context and engine profile; the MVP is unchanged.
  [vision](features/vision.md).
- **2 — Frontend: TypeScript + React, Zustand, shadcn/ui, Tailwind CSS.** Implemented; the UI
  talks to Go through Wails bindings and events. [frontend](standards/frontend.md),
  [ADR-0001 Wails v3](decisions/0001-wails-v3.md).
- **3 — SQLite from the start (not in-memory); settings and profiles stay JSON files.**
  Implemented: one dialogue database `lily-dialogue.db`; the voice spool is SQLite (15); a
  channel-bindings repository and table are planned for a future integrations contract.
  [persistence](architecture/persistence.md).
- **4 — Secrets: `.env` and environment variables; configuration via koanf.** Implemented; the OS
  keyring extends the lookup order (17): `process env > keyring > .env`.
  [settings-contracts](architecture/settings-contracts.md),
  [ADR-0009 profiles and secrets](decisions/0009-profiles-and-secrets.md).
- **5 — Discord: text and voice mandatory.** Planned, not implemented: `disgo`, `golibdave` and
  `opus-go`; `discordgo` is rejected (no DAVE); the assumed server/headless host was dropped from
  scope. [discord](integrations/discord.md).
- **6 — `omnivoice`: OpenAI-compatible TTS `POST /v1/audio/speech`; no STT server.** Implemented
  as its own adapter, not the `openai` profile; `pcm` streams by default and `wav` is one-shot;
  `voice` is optional with an empty default; `denoise` and `preprocess_prompt` are two-state and
  default `false` (22). [providers](architecture/providers.md),
  [ADR-0011 streaming TTS](decisions/0011-streaming-tts.md).
- **7 — Target OS: Windows now, Linux later; macOS not a priority.** Desktop only; CGO build with
  MinGW, shipped `onnxruntime.dll`, and malgo WASAPI shared mode.
  [runtime](architecture/runtime.md),
  [ADR-0005 cgo audio boundary](decisions/0005-cgo-audio-build.md).
- **8 — Audio is not stored as a whole.** Bounded in-memory buffers for the MVP; an optional
  future `Temp` audio spool would be off by default and require deletion, encryption and tests;
  the SQLite event spool is separate (15). [audio-pipeline](architecture/audio-pipeline.md).
- **9 — OpenCode reference: claudian (Obsidian plugin) for API patterns.** Reference only; no code
  copied. [opencode](integrations/opencode.md).
- **10 — Voice UX reference: OpenAI voice mode.** Implemented: microphone on/off for
  transcription only, volume, hands-free barge-in (`bargeIn` defaults on per item 64; AEC 23;
  noise suppression 24), optional arbiter, streaming TTS, devices and microphone meter (26), and
  300 ms settings auto-save. [voice](design/voice.md),
  [ADR-0011 streaming TTS](decisions/0011-streaming-tts.md).

## Decisions 11–19: voice pipeline, profiles and decisions

- **11 — Voice pipeline MVP (CGO audio build).** Implemented: per-session VAD on ONNX Runtime;
  `!cgo` stubs exist for tests only and there is no `server` build tag. **Voice is ordinary
  chat**: microphone enablement is target-free (item 66 removed conversation targets); disabling
  the microphone never cancels the reply, TTS or playback; replies use standard `reply.*` events;
  an empty STT transcript is no speech; no conversation-creation path exists (removed by item
  66). Settings include `playbackVolume`, `ttsVoice` and `bargeIn`.
  [audio-pipeline](architecture/audio-pipeline.md),
  [ADR-0005 cgo audio boundary](decisions/0005-cgo-audio-build.md).
- **12 — App tools via function calling.** Bounded tool loop with transient tool messages;
  future tools go only through the registry. An earlier amendment
  ([ADR-0023 move the active exchange on create_conversation](decisions/0023-move-exchange-on-create-conversation.md))
  moved the active exchange on conversation creation, but **item 66 supersedes it**:
  `create_conversation`, its built-in
  registration, exchange moves and conversation targets are removed; the bounded tool loop and
  standalone tools registry remain; built-in native tools were added later by item 69.
  [conversation-contracts](architecture/conversation-contracts.md),
  [ADR-0006 app tools](decisions/0006-app-tools.md),
  [ADR-0035 native desktop tools](decisions/0035-native-desktop-tools.md).
- **13 — Barge-in with an optional arbiter; headphones-first became hands-free (AEC 23).**
  Implemented. `bargeIn` defaults on for fresh and legacy-missing settings and explicit saved
  `false` is honored (item 64, superseding the earlier P6-before-default gate); microphone off
  never cancels reply, TTS or playback; an empty STT transcript is `NoSpeechDetected`; with no
  arbiter profile configured, barge-in yields immediately; outcomes follow item 18.
  [barge-in](architecture/barge-in.md),
  [ADR-0007 barge-in arbiter](decisions/0007-barge-in-arbiter.md).
- **14 — OpenCode is a future subagent/app tool with its own dialogue window, invoked by Lily's
  main model.** Planned, not implemented: not an external turn driver; Lily has no harness of its
  own; the external-turn API is removed; claudian is an API reference only (9).
  [opencode](integrations/opencode.md), [ADR-0006 app tools](decisions/0006-app-tools.md).
- **15 — Final-audit decisions.** Implemented: narrow voice-to-dialogue port; negotiated
  playback; SQLite voice spool with 256 + 768 slots (1024), which since item 66 stores only
  `voice.state`, `voice.transcript` and `voice.interruption` while reply events bypass it;
  startup recovery; non-blocking reply-stream close; one tool registry; mock excluded from
  production; ESLint 10 flat config; `onnxruntime.dll` shipped.
  [voice-contracts](architecture/voice-contracts.md),
  [ADR-0008 voice playback and event spool](decisions/0008-voice-playback-and-event-spool.md).
- **16 — Engine profiles are managed in the app.** Implemented: versioned `profiles.json` for
  LLM/STT/TTS/decision profiles; CRUD validated against descriptors; schema-driven parameters;
  no secrets in profiles; an in-use profile cannot be deleted; changes apply at the next engine
  build. [settings-contracts](architecture/settings-contracts.md),
  [ADR-0009 profiles and secrets](decisions/0009-profiles-and-secrets.md).
- **17 — Secrets live in the OS keyring.** Implemented on Windows Credential Manager; other
  platforms have an unavailable stub. Lookup is `process env > keyring > .env`; the UI is
  write-only and shows status only; an unavailable keyring falls back to environment variables
  or `.env`; old generic names and keyring entries are neither migrated nor read for profiles
  (21); values are never logged. [settings-contracts](architecture/settings-contracts.md),
  [ADR-0009 profiles and secrets](decisions/0009-profiles-and-secrets.md).
- **18 — Decision-model arbiter and barge-in outcomes.** Implemented: a `decision` profile type
  (engine id `decisions`) over the TypeSafe Jev `/decisions` choice API; error, timeout, low
  confidence or refusal yields. `yield` cancels and batches phrases as separate user messages;
  `continue` queues and batches pending phrases at natural reply end (barge-in pending phrases,
  not a message send queue); `retort` adds a transient system-prompt directive that is never
  stored; `silence` is a fourth barge-in-only outcome for an explicit request to stop talking:
  it cancels/drains like `yield`, leaves a terminal reply unchanged, and atomically saves pending
  + current phrases as user messages without a reply, generation or TTS. `silence` emits
  `voice.interruption` only after commit (also when superseded, for UI history reconciliation
  without changing a newer turn); a failed save reports `failed to save message` with no event
  and no automatic retry. Ordinary-turn silent replies remain future ([silent-replies](features/silent-replies.md)).
  [barge-in](architecture/barge-in.md),
  [ADR-0010 decision-model arbiter](decisions/0010-decision-model-arbiter.md),
  [ADR-0012 decision context budget](decisions/0012-decision-context-budget.md),
  [ADR-0034 silence as a barge-in outcome](decisions/0034-silence-barge-in-outcome.md).
- **19 — `config.json` holds scalar runtime settings and MCP servers.** Implemented: `dbPath`,
  `logLevel` and the optional `mcpServers` section (stdio and Streamable HTTP `type: "http"`;
  amended by item 67); plaintext MCP env/headers are the only secret exception; legacy
  `engines.*` and `arbiterProfileId` are ignored and legacy configuration is not migrated; a
  missing config file is not an error. Engine profiles and profile secrets stay in
  `profiles.json` and the keyring. [runtime](architecture/runtime.md),
  [settings-contracts](architecture/settings-contracts.md),
  [ADR-0009 profiles and secrets](decisions/0009-profiles-and-secrets.md),
  [ADR-0029 MCP tools and instructions](decisions/0029-mcp-tools-and-system-instructions.md).

## Decisions 20–29: TTS, secrets, AEC, context and statistics

- **20 — Streaming TTS is mandatory; `pcm` is the default.** Implemented: `omnivoice` streams
  s16le 24 kHz mono PCM in real time (disconnect aborts) and `wav` is one-shot; `speed` is
  optional from 0.25 to 4.0; chunks play incrementally; streaming is bounded by cancellation, a
  60 s idle timeout and an optional timeout. [providers](architecture/providers.md),
  [ADR-0011 streaming TTS](decisions/0011-streaming-tts.md).
- **21 — Profile secret references are derived.** Implemented: no stored or edited `secret_ref`;
  the name is derived as `LILY_<TYPE>_<ID>` (for example `llm/openai-main` →
  `LILY_LLM_OPENAI_MAIN`); profile IDs match `^[A-Za-z0-9][A-Za-z0-9_-]{0,63}$`; collisions are
  rejected; legacy references are ignored; old generic names and keyring entries are neither
  migrated nor read. [engines](architecture/engines.md),
  [ADR-0009 profiles and secrets](decisions/0009-profiles-and-secrets.md).
- **22 — Boolean profile parameters are two-state.** Implemented: plain JSON booleans; unset
  means `false`; no tri-state, pointer or server default; adapters send booleans explicitly; the
  UI switch defaults `false` and always sends a boolean. [engines](architecture/engines.md),
  [ADR-0009 profiles and secrets](decisions/0009-profiles-and-secrets.md).
- **23 — AEC always on: hands-free barge-in with vendored SpeexDSP 1.2.1.** Implemented; AEC runs
  whenever the microphone is enabled, independent of `bargeIn` and turn state; item 24 adds the
  AEC preprocessor controls (noise suppression toggle and dB level). `bargeIn` defaults on per
  item 64 (explicit saved `false` honored); the
  progressive Sparse→Speex hybrid runs in normal Lily with no flag. The echo-dominance gate and
  its diagnostics were removed by item 68
  ([ADR-0019](decisions/0019-echo-dominance-gate.md) is historical); P3/P6 owner-hardware
  verification is pending before hardware acceptance.
  [echo-cancellation](architecture/echo-cancellation.md),
  [ADR-0013 echo cancellation](decisions/0013-echo-cancellation.md).
- **24 — Noise suppression: toggle and dB level.** Implemented:
  `noiseSuppression` defaults `true`; `noiseSuppressionDb` ranges 0..40 dB with default 15 and
  step 1, and an out-of-range value fails with `ErrInvalidNoiseSuppressionDb`; originally the
  only user DSP controls. Speech-start sensitivity is a separate level gate, not an AEC or
  preprocessor control ([ADR-0038 manual microphone sensitivity](decisions/0038-manual-microphone-sensitivity.md)).
  Off bypasses preprocessor suppression while AEC keeps running. Under the progressive hybrid,
  suppression affects the Speex path only, not Sparse before handoff (potentially indefinitely;
  item 64). Legacy files load `true` and 15.
  [echo-cancellation](architecture/echo-cancellation.md),
  [ADR-0013 echo cancellation](decisions/0013-echo-cancellation.md).
- **25 — LLM context-window budget for chat history.** Implemented: the `openai` LLM profile has
  an optional `context_window` (default 16384 as form prefill only; absent or unset means **no
  trimming**). Stored history is trimmed newest to oldest by whole units, the newest must fit,
  the transient tool-call tail is never trimmed, and a message that does not fit fails with
  `ErrContextBudgetExhausted`; Settings blocks `maxTokens` above a quarter of the window. Since
  item 66 the separate lightweight context reader applies the same policy over bounded
  completion-only groups and never loads the whole history or the dialogue aggregate.
  [conversation-contracts](architecture/conversation-contracts.md),
  [ADR-0014 LLM context budget](decisions/0014-llm-context-budget.md).
- **26 — Audio devices, microphone level monitor and output volume.** Implemented: device IDs are
  opaque strings (empty means default, at most 256 runes, invalid IDs fail with
  `ErrInvalidAudioDevice`); capture failure is user-visible with no silent fallback; playback
  failure retries once with the default device; input changes apply at the next microphone
  enable, output changes at the next voice reply, volume is immediate; the microphone monitor
  emits `voice.micLevel` at about 10 Hz and is ephemeral.
  [audio-pipeline](architecture/audio-pipeline.md),
  [ADR-0015 audio devices and mic monitor](decisions/0015-audio-devices-and-mic-monitor.md).
- **27 — Settings UX and information-architecture refresh.** Implemented: wider column (896 px),
  Model/Audio/Voice/Engine profiles tabs (extended by item 45 to Model/Audio/Voice/Advanced/Engine
  profiles and by item 67 with Tools/Instructions tabs), collapsed advanced arbiter prompts,
  sticky save footer; no new npm dependencies; Engine profiles stays mounted so drafts and
  secrets survive; 300 ms auto-save unchanged.
  [design/settings](design/settings.md), [frontend-state](standards/frontend-state.md).
- **28 — Sound tags are hidden only in chat display.** Implemented: hiding is UI-only in
  assistant text; stored text, `reply.*`, LLM history and TTS input stay verbatim; tags come
  from the provider's sound-tag capability list and match unconditionally and case-insensitively;
  a partial trailing tag is hidden while streaming; a terminal message that becomes blank after
  hiding shows the raw text. [design/chat](design/chat.md),
  [providers](architecture/providers.md).
- **29 — Dialogue statistics scope.** Implemented: every assistant reply keeps per-message
  statistics, failed and cancelled included (legacy replies have none); an append-only `usage`
  ledger records one entry per metered call (LLM step, tool, arbiter, STT, TTS) with kind,
  attribution, snapshot, outcome, timing, quantities, pricing snapshot and cost. Views are
  **Overall** (per-kind rows, never summing across units) and per `(kind, profileId, model)`.
  Numbers and names only: no message text, no audio, local database. Since item 66 usage is
  global across the dialogue lifetime with an all-time summary, bounded paged detail and retained
  per-message attribution, with no conversation scope.
  [statistics](architecture/statistics.md),
  [ADR-0016 dialogue statistics](decisions/0016-dialogue-statistics.md).

## Decisions 30–39: statistics, journal, rendering and UX principles

- **30 — Cost estimation.** Implemented: optional price parameters per profile kind — USD per 1M
  tokens (LLM, decision), USD per audio minute (STT), USD per 1M input characters (TTS;
  audio-minute pricing is P2); **USD only**, no conversion (currency change is P2). Unset
  means unpriced, never $0; `0` means free. Prices and model are snapshotted per record, so edits
  never rewrite history; integer micro-USD and always an estimate; tools never billable.
  [statistics](architecture/statistics.md),
  [ADR-0016 dialogue statistics](decisions/0016-dialogue-statistics.md).
- **31 — Statistics UI.** Implemented: assistant-bubble hover/focus meta line (failed and
  cancelled included) shows known segments only and expands inline; a collapsible right panel
  shows Overall and per-profile views, collapsed by default with session-only open state; the
  composer context-occupancy ring opens the panel with **Overall** selected. No live counters
  while streaming; unknown values show "—" or stay hidden, never 0. The panel is chart-led and
  resizable per item 32. [design/statistics](design/statistics.md),
  [ADR-0016 dialogue statistics](decisions/0016-dialogue-statistics.md).
- **32 — Statistics panel charts and resize.** Implemented: chart-led, resizable panel using
  `recharts` ^3.11.3 (MIT) and shadcn Charts; resizable from the left edge (default 360 px,
  minimum 320 px, maximum 640 px and container − 360 px; normal/shrink/overlay modes; drag,
  keyboard and double-click; width is session-only); charts have `role="img"` and an
  `aria-label`; the honesty rules above are unchanged.
  [design/statistics](design/statistics.md),
  [ADR-0016 dialogue statistics](decisions/0016-dialogue-statistics.md).
- **33 — Journal window and logging rework.** Implemented: a separate Wails window
  (`/journal.html`) reads the rotating log with a logging-level control; no debug console. One
  shared level in `config.json` `logLevel` applies to file and stderr (`LILY_LOG_LEVEL`
  overrides and locks it); fresh install uses `debug`; files are JSON Lines and stderr is text;
  25 MiB cap; Wails' own logger is discarded (accepted trade-off: its warnings and errors are
  silent). Level changes apply live; sidebar `Journal` and `Ctrl+Shift+L`; UI polling with no
  new Wails events; no clear or truncate. [journal](architecture/journal.md),
  [ADR-0017 journal window and JSONL log](decisions/0017-journal-window-and-jsonl-log.md).
- **34 — TTS phrase length limit.** Implemented: user setting replaces the fixed 40-rune limit —
  default 120 runes, range 20..1000, slider step 10; read once per reply; a read error falls back
  to 120 with a warning. One limit: first sentence boundary at or beyond the limit, crossing
  sentence kept whole, no comma/space or hard cut; remainder flushed. Short replies are voiced
  at reply end. [audio-pipeline](architecture/audio-pipeline.md),
  [ADR-0018 TTS phrase limit](decisions/0018-tts-phrase-limit.md).
- **35 — Per-message statistics in the statistics panel.** Implemented: a **Messages** block
  with one accordion per message showing text and statistics for all metered kinds, in both
  profile views and Overall; decision calls are grouped per interrupted assistant reply. Raw
  decision-response JSON (at most 64 KiB, never prompt, state or message text) is stored, which
  amends the ADR-0016 privacy wording. Attribution covers all kinds: TTS to the reply, STT to
  the user message via deferred attribution, decision calls to the interrupted reply.
  [statistics](architecture/statistics.md),
  [ADR-0020 per-message statistics](decisions/0020-per-message-statistics.md).
- **36 — Lively chat rendering: reasoning and tool-call artifacts, Markdown, font and motion.**
  Implemented: persisted reasoning ("thinking") and generic tool-call artifacts, no skills
  concept; `preserveThinking` defaults true and explicit `false` is kept, gating history
  reasoning replay; Markdown rendered after the TTS sound-tag filter (GFM, URL allowlist); Onest
  variable font (Inter and Geist rejected); CSS-only motion honoring `prefers-reduced-motion`;
  frontend dependencies owner-approved in
  [ADR-0022 lively chat rendering](decisions/0022-lively-chat-rendering.md). The card
  presentation is superseded by the reply activity summary in item 65; persisted artifacts and
  replay rules remain. [conversation-contracts](architecture/conversation-contracts.md).
- **37 — Persona comes from the user's prompt; the UI imposes none.** Principle; no UI change:
  Lily's character and persona are defined by the user's prompt and the interface adds no
  personality of its own. [design/ui-ux](design/ui-ux.md#ux-principles),
  [design/settings](design/settings.md#model-tab).
- **38 — Keep the purple accent; interface density unchanged.** Current behavior: the `primary`
  purple accent stays; the owner has no density preference, so the current density stays.
  [design/ui-ux](design/ui-ux.md).
- **39 — Per-message statistics stay hover/focus-revealed.** Current behavior: assistant-bubble
  metadata and detail stay hidden until hover or focus (31); no always-visible variant.
  [design/chat](design/chat.md#per-reply-statistics).

## Decisions 40–49: statistics panel, message actions and settings

- **40 — Statistics panel stays on-demand; the context ring toggles it.** Implemented: panel
  stays collapsed by default and session-only (32); its first screen is unchanged (tokens and
  breakdown). The composer context-occupancy ring toggles the panel closed and open: while
  closed it opens with **Overall** selected, while open a click closes it. Closing from the
  panel does not steal focus from a control that stays mounted.
  [design/statistics](design/statistics.md),
  [design/chat](design/chat.md#context-occupancy-ring).
- **41 — Conversation deletion requires confirmation.** Withdrawn by item 66: there are no
  conversations or list, so there is nothing to delete, and the historical rule that deletion
  needs confirmation no longer applies. Historical precedent (later moot, not rejected): the old
  Radix alert dialog was an accepted exception to "minimum of modals" for deletion confirmation;
  item 66 removed conversations, so the exception is moot rather than overturned.
  [design/chat](design/chat.md), [design/ui-ux](design/ui-ux.md#ux-principles).
- **42 — Send the next message while a reply streams; queued messages wait.** Accepted as a
  future plan; the per-conversation queue form is obsolete under item 66, and a single-dialogue
  queue is deferred without a timeline. Owner clarification: while generation is active, new
  sends stay prohibited (rejected/unavailable) until a queue exists; a future queue was not
  rejected forever. Architecture, display and storage remain undecided.
  [message queue](features/message-queue.md).
- **43 — Message actions: Copy, Retry, Edit.** Copy implemented; Retry and Edit planned, not
  implemented. Per-message Copy exists on user and assistant bubbles: copies user plain text or
  the assistant's visible text (sound tags hidden, as displayed), revealed on hover or focus and
  always on touch, reports `Copy` → `Copied` or `Copy failed` with screen-reader status, uses the
  shared clipboard helper with Wails fallback. Message-level undo/redo of user edits and
  rollbacks is a separate future feature, feature doc only
  ([message undo/redo](features/message-undo-redo.md)).
  [design/chat](design/chat.md#message-thread).
- **44 — Reasoning blocks collapsed by default.** Implemented with item 57: reasoning starts
  collapsed and never auto-opens — manual click only, streaming or settled (item 36 defined the
  cards). Presentation superseded by item 65: the activity summary and entries replace the cards,
  keeping collapsed-by-default and manual-open.
  [design/chat](design/chat.md#reply-activity).
- **45 — Advanced settings group; interrupting Lily counts as a new message.** Implemented: five
  tabs — Model, Audio, Voice, Advanced, Engine profiles (item 67 adds Tools and Instructions
  tabs). Advanced holds Generation parameters and
  Interruptions (voice barge-in switch, Decision model, collapsible Decision and retort prompts
  disclosure with invalid prompts discoverable via Review prompts). Model keeps LLM profile,
  context window, preserve reasoning and system prompt; Voice keeps STT/TTS profiles, TTS voice,
  phrase limit and noise suppression. Model and Advanced edits save as one grouped default-model
  write with validation dots on Voice and Advanced and a Model Max tokens cue linking to
  Advanced; an empty LLM profile is valid on a fresh install. No new interruption preference
  exists: interrupting Lily counts as a new message when barge-in is on; with no Decision model
  selected Lily stops and treats speech as a new message. `bargeIn` defaults on for fresh and
  legacy-missing settings and explicit saved `false` is honored (item 64, superseding the earlier
  P6-before-default gate in this item); P3/P6 remain pending.
  [design/settings](design/settings.md#advanced-tab),
  [design/voice](design/voice.md#barge-in-and-interruption).
- **46 — Engine profile editing in a modal dialog.** Implemented: editing opens a controlled
  Radix dialog in the main window (accepted exception to "minimum of modals"); adding stays
  inline and delete confirmation stays inline. Creating transitions into the edit dialog with
  "Profile saved."; saving an edit keeps it open with "Profile saved."; Cancel, Close and Esc
  discard only unsaved profile fields while API-key Set/Clear remain immediate persisted
  operations independent of the dialog. Outside dismissal is prevented; pending save or key
  mutations block dismissal and duplicate submits; focus is trapped and restored to the trigger;
  a reload-after-save error stays local with Retry repeating only the reload.
  [design/settings](design/settings.md#engine-profiles-tab).
- **47 — Russian localization.** Planned, not implemented: the UI needs Russian; the English UI
  stays until i18n is built; implementation and architecture are decided later.
  [localization](features/localization.md),
  [design/ui-ux](design/ui-ux.md#ux-principles).
- **48 — Voice can be disabled in settings; enabled by default.** Implemented:
  `microphoneEnabled` and `lilyVoiceEnabled` are independent persistent settings, both enabled
  by default (legacy files missing them load `true`; explicit `false` preserved), exposed in
  Settings → Voice `Voice controls`, published through a lock-free snapshot and enforced at the
  backend fail-closed. Turning them off stops capture or playback immediately and reconciles
  after successful writes. Scope resolved by item 54 and
  [ADR-0026 voice capabilities, playback suppression and metering](decisions/0026-voice-capabilities-playback-suppression-and-metering.md).
  [design/voice](design/voice.md#level-meter-and-settings-capabilities),
  [design/settings](design/settings.md#voice-tab).
- **49 — Live signal-level visualization during conversation.** Implemented as desirable and
  unobtrusive: calm, non-clickable, `aria-hidden` input-level meter shown only during confirmed
  capture with the microphone capability on — dashed destructive-styled meter (dot, horizontal
  dashed meter, static gradients, no pulse) in the Chat composer control row and solid-bar meter
  in the expanded Settings voice panel. Capture publishes `voice.micLevel` as the single
  publisher (ADR-0026); meters subscribe locally. Chat placement updated by item 63.
  [design/voice](design/voice.md#level-meter-and-settings-capabilities).

## Decisions 50–57: voice controls, settings and chat presentation

- **50 — Immediate stop-playback button for Lily's speech.** Implemented as desirable:
  `Stop playback` in the voice controls (inline Chat composer row or expanded Settings panel)
  appears while a reply is playing and stops current assistant speech without cancelling
  generation, emitting `reply.cancelled` or disabling the microphone; the turn stays `Thinking…`
  until the reply finishes. Failures use the dismiss-only `voice.stopPlayback` error.
  [design/voice](design/voice.md#stop-playback).
- **51 — Conversation auto-titles via a future small-model setting.** Withdrawn for conversations
  by item 66: no conversation object or title; titles for future tasks are a separate later
  decision. The idea was a "small model" setting for auxiliary tasks such as auto-titling; never
  implemented. Manual rename (56) is withdrawn too. [small model](features/small-model.md),
  [design/chat](design/chat.md).
- **52 — Answer presentation stays chat bubbles.** Current behavior: Lily's answers keep the
  chat-bubble presentation; free-form document styling is rejected for now.
  [design/chat](design/chat.md#message-thread).
- **53 — Onboarding setup wizard is deferred.** Deferred, not planned now: no setup wizard for a
  missing LLM profile; the existing "open Engine profiles" hint stays; future work, not an open
  question. [design/ui-ux](design/ui-ux.md#known-limitations-and-ux-backlog),
  [design/settings](design/settings.md#model-tab).
- **54 — Two separate voice-disable settings.** Implemented: two independent persistent toggles
  in Settings → Voice `Voice controls` — `Microphone` (voice input) and `Lily's voice` (TTS
  playback). Both disabled gives plain text UI; both enabled by default. Edits flush immediately;
  turning one off stops active or connecting capture or current playback without waiting for the
  save; failed saves stay retryable in the footer; backend enforcement fails closed, and silent
  turns still stream and persist without TTS. The voice microphone control manages the current
  capture session, not the global permission; technical unavailability is distinguished from
  user disable with the reason shown at the disabled control; the Audio tab disables the input
  select and meter with `Microphone is off in Settings → Voice.`. Enabling the microphone stays
  available only in Chat (target-free after item 66); Settings can stop an active capture.
  Chat placement updated by item 63.
  [design/voice](design/voice.md#level-meter-and-settings-capabilities),
  [design/settings](design/settings.md#voice-tab).
- **55 — Default barge-in on; echo fix is the implementation dependency.** Accepted: barge-in
  defaults on (interrupting Lily counts as a new message; arbiter and interruption controls are
  in Advanced, item 45; no new interruption preference exists). Implementation dependency, not
  an owner question. Item 64 supersedes the earlier P6-before-default gate for single-user
  preproduction: progressive hybrid AEC ships in normal Lily immediately with no flag, `bargeIn`
  defaults on for fresh and legacy-missing settings, explicit saved `false` is honored. P3/P6
  remain pending before hardware acceptance; ADR-0026 adds no interruption preference
  ([Pending gates](#pending-gates-and-unverified-items)).
  [design/voice](design/voice.md#limitations-and-pending-gates),
  [echo-cancellation](architecture/echo-cancellation.md).
- **56 — Manual conversation rename.** Withdrawn by item 66: conversations and
  conversation-scoped titles are removed along with the rename API and inline editor. Historical
  constraint: trimmed 1..200-rune title, accessible inline editor, optimistic reorder;
  auto-titles were tied to the same object (items 51, 62). [design/chat](design/chat.md).
- **57 — Reasoning blocks and tool-call cards open only on manual click.** Implemented: start
  collapsed, shown only by manual click — no auto-open while streaming and no auto-collapse or
  status-driven open state; resolves the item 44 clarification. Presentation superseded by item
  65: activity summary line and entries replace the cards with the same manual-open rule.
  [design/chat](design/chat.md#reply-activity).

## Decisions 58–61: voice surface and error wording

- **58 — One voice surface owned by the main window at the composer.** Implemented from the
  design recommendation; Chat placement was superseded by item 63: Chat voice control is inline
  in the composer control row (`Dictate`/`Stop` pill, dashed level meter, one status region,
  connecting/cancelling/stopping states, `Stop playback`, errors below the row), with no separate
  panel above the composer. No voice elements in the chat header. The app owns one voice panel
  shared by Chat and Settings above the save footer outside scrolling content (also in loading
  and settings-load error states). In Settings the panel keeps its `Mic on`/`Mic off` toggle,
  solid meter and visibility rules, shows only while a voice session is active, connecting or
  needs attention, and cannot enable new capture. Full-width error notices below the controls use
  the item 61 policy (`voice.status` Retry; `voice.runtime` and `voice.stopPlayback` dismiss) with
  no duplicate live announcements. Microphone on/off and Lily speaking are independent; `Stop
  playback` stops TTS without cancelling generation or disabling the microphone. P6 unchanged;
  item 64 supersedes the default flip (`bargeIn` defaults on, P3/P6 pending).
  [design/voice](design/voice.md#voice-panel),
  [design/ui-ux](design/ui-ux.md#voice-panel-implemented),
  [ADR-0026 voice capabilities, playback suppression and metering](decisions/0026-voice-capabilities-playback-suppression-and-metering.md).
- **59 — Queued-message display and behavior.** Accepted for the historical per-conversation
  queue, obsolete under item 66; no queue UI exists. A future single-dialogue queue is deferred
  without a timeline; display and behavior — including whether the old queue strip, pause/resume
  and storage rules survive adaptation — are undecided. Owner clarification: new sends stay
  rejected/unavailable while generation is active until such a queue is implemented.
  [message queue](features/message-queue.md).
- **60 — Background generation marker in the sidebar and Settings.** Implemented; revised by
  item 66: with the conversation list gone, a single static incomplete-ring marker remains on
  the `Chat` navigation item in Settings while any reply is generating (tooltip `Generating
  reply`, accessible description, polite status). No pulse, token counter, completion badge or
  unread marker. [design/ui-ux](design/ui-ux.md#cross-screen-states),
  [frontend-state](standards/frontend-state.md).
- **61 — Error wording: localizable explanation, expandable `Details`, `Retry` where
  applicable.** Implemented, with one residual. A shared frontend failure model with a closed
  operation set maps failures to an English explanation and action copy, never guessing a cause
  from provider text; unknown or foreign operations use generic wording. The optional diagnostic
  keeps only an original message string (no objects, stacks, causes or metadata), capped at 2048
  code points; `ErrorNotice` shows the copy plus a native `Details` `<pre>` only when a real
  diagnostic exists, as plain text with no Markdown, HTML, active links or provider-text
  translation. `Retry` and `Dismiss` are caller-owned; errors use `role="none"` inside ancestor
  live regions so none is announced twice. One error, one primary place: specific reply failure
  lives under that message (`reply.generate`) with session-only diagnostics keyed by message ID
  that survive reconcile and are cleared with the message; historical failures are generic with
  no `Details`; no fake `Retry` (real message `Retry` is deferred to item 43). Banner `Retry`
  applies only to read operations such as history loads, never mutations or send; retained sends
  show a composer notice with no `Retry`. Settings load and footer retry the refresh or only
  failed fields; profile list load/reload (`profiles.load`) retries reload only (including the
  local reload-after-save error in the edit dialog) and never resubmits a save; profile save
  (`profiles.save`) and delete/in-use (`profiles.delete`) show `Details` and no `Retry` because
  the action remains; secret set/clear failures retry only while repetition is meaningful; client
  and field validation stay inline; audio device, monitor, statistics and Messages errors keep
  separate local Retry; voice runtime errors dismiss, only a failed status fetch retries, and
  failed playback uses the dismiss-only `voice.stopPlayback` operation ("Could not stop Lily's
  speech." / "Try again from the voice controls."); the microphone control carries no raw error
  title. Journal viewer init, read, level and location errors use the policy while log records
  stay technical and verbatim; startup uses the policy with no `Retry`. `Stop` is a status, not
  an error. Residual: per-message `Retry` awaits item 43. Explanations are English now and ready for
  translation; provider diagnostic text is not. [design/ui-ux](design/ui-ux.md#errors-and-feedback),
  [design/chat](design/chat.md#message-thread), [design/voice](design/voice.md#errors).

## Decisions 62–63: small model and composer redesign

- **62 — Small-model setting and conversation auto-title policy.** Planned, not implemented,
  withdrawn as a conversation-title policy by item 66 (no conversation object or title). Decided
  shape: optional `Small model` selector in Settings → Model under the main LLM profile, default
  `Off`, options existing `llm` profiles, scope only conversation auto-titles, one background
  request after the first successfully completed exchange, `Conversation title` usage purpose;
  manual rename won. Those title rules no longer apply; any future task-title or
  auxiliary-model decision is separate. [small model](features/small-model.md).
- **63 — Chat composer redesign and global LLM profile quick selector.** Implemented; supersedes
  item 58's Chat placement. The composer is a rounded input card with a borderless auto-growing
  textarea (40–160 px, width-aware) and an embedded Send button on the right; no attachment
  control. A wrapping control row below holds the inline Chat voice control on the left and the
  context indicator plus a global LLM profile selector on the right with a transient `Applying
  profile…` hint; voice errors render full-width below the row. The Chat voice control is a
  `Dictate` / destructive `Stop` action pill with a dashed `aria-hidden` level meter; connecting,
  cancelling and stopping states live in one polite status region that also carries the
  interruption line and `Stop playback` (only while a reply is playing); focus from a
  disappearing `Stop playback` restores sensibly. Settings bottom voice panel unchanged. The
  global LLM profile selector offers `llm`
  profiles only (label `model.trim() || id`, disabled and placeholder states for loading,
  unavailable, empty or missing) and updates the global default LLM profile through the existing
  settings update path with immediate flush — no backend, API or schema change — applying to the
  next reply or voice turn. Switch state is optimistic and separate from committed settings;
  rapid switches are allowed and the latest request alone settles visible state. A
  target-profile quarter-window conflict with current Max tokens is blocked before queuing with
  an inline dismiss-only alert; a failed write rolls back to the committed selection, shows an
  inline `settings.save` notice with `Retry`/`Dismiss`, and cleans matching failed or queued
  default-model edits while preserving unrelated pending fields and explicit profile IDs; a
  successful write with a failed refresh keeps the committed selection and an unrefreshed
  overlay until refresh or load; later non-selector successful writes clear settled selector
  failures. While a switch is pending, Chat blocks new text submission (Send disabled, Enter
  ignored, draft preserved) and starting new microphone capture, while active capture, `Stop`,
  `Stop playback`, Settings actions and running turns stay usable; an ongoing capture may still
  produce a voice turn that reads the old backend profile at turn start (accepted race, no
  backend coordination). Settings → Model shows the effective pending profile; edits during
  pending carry the target, and an explicit Settings profile choice wins and saves without silent
  rewrite. `voice.stopPlayback` copy is "Try again from the voice controls."
  [design/chat](design/chat.md#composer), [design/voice](design/voice.md#voice-panel),
  [design/ui-ux](design/ui-ux.md#voice-panel-implemented),
  [frontend-state](standards/frontend-state.md#settings-draft-and-autosave),
  [settings-contracts](architecture/settings-contracts.md#settings-validation-and-update-semantics).

## Decisions 64–66: preproduction barge-in and one dialogue

- **64 — Preproduction default barge-in on and progressive Sparse→Speex hybrid AEC.** Accepted
  for single-user preproduction; supersedes the P6-before-default gate in items 13, 23, 45 and
  55. Progressive Sparse→Speex hybrid echo cancellation runs in normal Lily immediately with the
  microphone, no feature flag or switch: Sparse and Speex run in parallel; Sparse starts with
  40 ms prior history, its available range grows by 10 ms frames up to 300 ms, lag is refined at
  sample resolution (not quantized to 10 ms); Speex runs raw with default 60 ms filter and 10 ms
  guard tuning; output hands off from Sparse to Speex 2 s after calibration or realignment and
  completes with an 80 ms fade. Reset restarts the progressive cycle; a reference discontinuity
  clears Sparse history but not the handoff or Speex state. Noise suppression affects the Speex
  path only, not Sparse until handoff, potentially indefinitely. `bargeIn` defaults to `true` for
  fresh and legacy-missing settings; explicit saved `false` is honored (half-duplex). P3/P6
  owner-hardware verification of the combined hybrid remains pending before hardware acceptance;
  Sparse-only trials do not verify it. The echo-dominance gate and its diagnostics were removed
  by item 68 ([ADR-0019](decisions/0019-echo-dominance-gate.md) is historical); valid mixed
  evidence is no longer an open task; diagnostics report Speex only; no automatic microphone
  opening exists. Only owner evidence changes a gate.
  [echo-cancellation](architecture/echo-cancellation.md),
  [ADR-0013 echo cancellation](decisions/0013-echo-cancellation.md),
  [testing-voice](standards/testing-voice.md#hardware-measurement-gates).
- **65 — Reply activity index, compact action UI and provider-independent TTS.** Accepted and
  implemented after independent review PASS. A versioned ordered activity index persists
  atomically on assistant messages; legacy messages carry no activity version and are not
  backfilled. Storage is strict and typed with foreign keys, restored without a JSON codec;
  malformed data, unknown or duplicate keys and invalid records fail closed, aborting the write
  transaction and startup and leaving the original data intact. The rationale is that typed
  storage enforces artifact shape at the storage boundary, and a strict conversion fails closed
  instead of silently dropping unknown fields. Positions are stable append/update-only (reorder
  unsupported); a destructive downgrade is test-only and loses activity. Exchange-move behavior
  and the incremental migration chain were superseded by item 66 (fresh schema); the activity
  model is retained without exchange moves. Payloads stay canonical; ordinary text is classified
  by round without text heuristics; one compact summary line sits above the bubble with
  provisional text until classification, final text is only in the bubble and message Copy, tool
  names carry trusted metadata for counters and grouping, entries expand independently with
  expansion persisted by entry ID only, and legacy or unknown activity falls back safely. Live
  voice reasoning, tool and activity events use an out-of-band sink bypassing the event spool;
  speech eligibility comes from the first technical round streaming with a tool-boundary flush,
  confirmed final spoken once after successful completion, action-only success adds no speech,
  and Decision `currentReply` is limited to speech-eligible text; replay and barge-in rules
  unchanged. The deferred direction (external OpenCode tasks and result announcements) and
  undecided questions (announcement timing, restart, ambiguous cancel, launch race, long local
  tools) remain open and unimplemented. Full decisions, alternatives, consequences and
  verification goals:
  [ADR-0027 reply activity and provider-independent TTS](decisions/0027-reply-activity-and-provider-independent-tts.md).
- **66 — One Lily dialogue, turn history, shared text/voice stream and global usage.** Accepted
  and implemented per [ADR-0028 one Lily dialogue and history](decisions/0028-one-lily-one-history.md);
  supersedes the
  conversation/container and queue/title parts of items 11, 12, 41, 42, 51, 56, 59, 60 and 62,
  and the per-conversation schema and move parts of item 65. One dialogue with no conversation
  identifier, conversation aggregate, list, archive, create, rename, delete, auto-title,
  `create_conversation` tool or exchange move; the sidebar keeps its full shell only (Chat,
  Settings, Journal, reserved future area with no fictitious entries). A Turn is one accepted
  batch of user messages plus one assistant reply: begun atomically with validation and model
  build before writes, streamed with current-reply-only checkpoints, finalized atomically with
  reply statistics, recovered at startup as failed `"interrupted by restart"` keeping the batch.
  One active reply is identified by `replyID`; stale or terminal cancels are no-ops, one
  terminal claim wins, and new sends are rejected/unavailable while a reply is active (no send
  queue in this step; a future single-dialogue queue deferred without a timeline). UI history
  reads bounded `seq` keyset pages (opaque cursor, default 50, maximum 200), and a separate
  lightweight context reader preserves the ADR-0014 whole-unit budget without loading the whole
  history (history is not memory). Tools remain model-invoked (custom registry entries plus
  configured MCP servers, item 67) with no built-in tool at that time; built-in native tools were
  added by item 69. Typed text and STT share one bootstrap
  turn coordinator and stream; TTS speaks
  both origins when `lilyVoiceEnabled`, regardless of the microphone, and fails closed when
  disabled or unreadable; speech eligibility stays per item 65; an accepted typed send after a
  terminal reply retires residual speech as an interruption before the new turn (rejected or
  stale sends do not, and explicit typed text does not call the decision model). Usage is global
  and all-time with bounded paged detail and retained per-message attribution in an append-only
  ledger with no conversation column, cascade or re-attribution. The schema is one SQL-only
  Goose `000001_init.sql` in a fresh `lily-dialogue.db`; legacy `lily.db` is untouched, explicit
  legacy environment paths are rejected, incompatible schemas fail closed and there is no data
  transfer. Memory, tasks, future task titles, integrations, a future single-dialogue message
  queue and other deferred topics are separate later decisions; the old per-conversation queue
  (items 42 and 59) is obsolete and a future queue is deferred, while conversation titles and
  rename (items 51, 56 and 62) are withdrawn. Verification: automated Go build/tests/race/lint,
  temporary SQLite, fake providers, frontend pure-module/build/lint and mock smoke are recorded
  in the owning documents; native desktop, real providers, audio hardware, a user database and
  P3/P6 echo hardware acceptance remain unverified.
  [conversation-contracts](architecture/conversation-contracts.md),
  [persistence](architecture/persistence.md), [statistics](architecture/statistics.md),
  [domain-model](architecture/domain-model.md), [design/chat](design/chat.md),
  [design/statistics](design/statistics.md), [design/voice](design/voice.md).

## Decision 67: MCP tools and system instructions

- **67 — MCP tools with trust and ordered system instructions.** Implemented: `config.json` keeps
  its path and gains `mcpServers` (stdio and Streamable HTTP `type: "http"`); MCP `env`/`headers`
  are plaintext only in that section, the single secret exception, while engine-profile secrets
  keep derived references, keyring and environment/`.env` precedence (17, 21); MCP values and URL
  credentials/query are never shown to the UI or logs, only key names and a sanitized URL.
  Server trust is confirmed per exact SHA-256 fingerprint covering env/headers and configuration;
  changes require re-confirmation, reload is manual, invalid config keeps the working server,
  revocation save failure fails closed in memory until restart, and untrusted servers never start.
  Preferences (per-server/per-tool switches default on, trust) live in `settings.json`; new
  tools are enabled automatically; the global tool switch is neutral settings-owned tool access
  (default on, persisted under the compatibility JSON key `mcpEnabled`) and gates all offered
  tools, with MCP reading that snapshot read-only and reconciling runtime sessions; disabling a
  server or tool takes effect on the next reply, and a reply's tool binding is rechecked before
  dispatch so revocation can never reach a replacement server. stdio runs with
  user permissions, not sandboxed, with allowlisted parent environment and unpinned parent `PATH`;
  trusted server output remains untrusted model content; errors are sanitized and bounded.
  System instructions are ordered, named, toggleable settings (max 64; name ≤100 runes, content
  ≤16 KiB) appended after the profile system prompt and before the transient directive for text
  and voice, snapshotted once per send and never stored in dialogue. The context budget never
  excludes tools: it trims history or fails with `ErrContextBudgetExhausted` before the request.
  OAuth, skills and code mode are not implemented. MCP is a standalone supporting runtime in
  `internal/mcp`, not a DDD context; only bootstrap imports it and owns wiring, the tool pool
  and the MCP/tools UI adapters; `mcptools` is only the MCP source adapter.
  [ADR-0029 MCP tools and instructions](decisions/0029-mcp-tools-and-system-instructions.md),
  [ADR-0030 MCP supporting runtime](decisions/0030-mcp-supporting-runtime.md),
  [ADR-0036 neutral global tool access](decisions/0036-neutral-global-tool-access.md),
  [ADR-0037 tool pool package](decisions/0037-toolpool-package.md),
  [settings-contracts](architecture/settings-contracts.md),
  [conversation-contracts](architecture/conversation-contracts.md),
  [runtime](architecture/runtime.md), [design/settings](design/settings.md).

## Decision 68: Echo-dominance gate removal

- **68 — Echo-dominance gate and its diagnostics removed.** Accepted and implemented; supersedes
  the gate parts of items 23 and 64 and withdraws
  [ADR-0019](decisions/0019-echo-dominance-gate.md) (historical, kept without rewriting). The
  EchoGate (Shadow mode, `EchoGateConfig`/`EchoGateMode` and errors, `WithEchoGate`), per-frame
  echo evidence (`EchoEvidence`, `EchoOptions.Evidence`, `InvalidateEvidence`), provisional
  startup diagnostics and the adapter evidence options are removed. `Process` returns only
  error (the SpeexDSP adapter always returns nil; the engine has no runtime error surface);
  `OnReferenceDiscontinuity` reports reference continuity gaps and generation changes and
  clears Sparse history without resetting Speex or the handoff timeline (a no-op on SpeexDSP).
  AEC diagnostics no longer emit gate or provisional lines or echo/gate fields. The progressive
  Sparse→Speex hybrid stays in normal Lily with no flag; VAD, STT and barge-in behavior is
  unchanged. P3/P6 owner-hardware verification of the combined hybrid is still pending before
  hardware acceptance and unconfirmed; the echo-only acceptance criterion (no VAD speech start
  and no STT request) is kept, and valid mixed evidence is no longer an open task.
  [echo-cancellation](architecture/echo-cancellation.md),
  [voice-contracts](architecture/voice-contracts.md#echo-cancellation),
  [ADR-0013 echo cancellation](decisions/0013-echo-cancellation.md),
  [testing-voice](standards/testing-voice.md#hardware-measurement-gates).

## Decision 69: Native desktop tools

- **69 — Native desktop tools under the global tool switch.** Accepted and implemented per
  [ADR-0035 native desktop tools](decisions/0035-native-desktop-tools.md): six built-in tools
  (`datetime`, `read_file`, `list_directory`, `open_application`, `clipboard`, `system_info`)
  run with the user's existing rights without elevation and with no per-tool permissions; the
  neutral settings-owned default-on global tool switch gates native and MCP tools, and reply
  tool bindings are tied to the advertised access generation and source so switching off revokes
  old calls and switching back on does not revive them. `read_file` and `list_directory` provide bounded read-only access
  to UTF-8 text and non-recursive listings under `<configDir>/workspace`, exclude secret-like
  names and never fall back to another directory when the workspace is unavailable;
  `open_application` accepts only trusted fixed application IDs with no model-supplied executable
  paths, commands or arguments; `clipboard` reads or writes plain text on the Windows system
  clipboard only on demand and does not monitor changes; `datetime` and `system_info` expose only
  fixed non-sensitive facts. Tool arguments and results, including clipboard text and workspace
  content, can reach the model provider and persist in local conversation history; results are
  bounded per tool (64 KiB reads, 16 KiB clipboard writes, 200 list entries) and stored artifacts
  clip at 16 KiB with a truncation flag, while large transient results still count against the
  context budget. Revocation cannot recall disclosed data or undo a clipboard write or launch.
  Native tools live in `internal/nativetools`, a supporting adapter consumed only by bootstrap
  wiring with dependencies limited to the standalone tools contract, the standard library and
  `golang.org/x/sys`; `internal/tools` itself has no built-in tools.
  [ADR-0035](decisions/0035-native-desktop-tools.md),
  [ADR-0036 neutral global tool access](decisions/0036-neutral-global-tool-access.md),
  [ADR-0037 tool pool package](decisions/0037-toolpool-package.md),
  [contexts](architecture/contexts.md),
  [conversation-contracts](architecture/conversation-contracts.md),
  [settings-contracts](architecture/settings-contracts.md),
  [runtime](architecture/runtime.md), [design/settings](design/settings.md).

## Frontend architecture decisions (owner-confirmed 2026-12-30)

- **Strict FSD, pages-first, for the frontend (supersedes the FSD-lite decision of 2026-12-26).**
  Layers `app → pages → widgets → features → entities → shared`; imports point down, slices on the
  same layer do not import each other, and consumers use a slice's public index. Boundary checks
  run in `npm run lint` through Steiger: rules and limits in [frontend](standards/frontend.md),
  dependency details in [libraries](standards/libraries.md).
  [ADR-0032 pages-first FSD](decisions/0032-frontend-fsd-pages-first.md).
- **Zod for frontend validation.** Zod 4.6.7 (`zod/mini`) is used for shared max-tokens
  validation in Chat and Settings; other handwritten checks migrate incrementally. Go remains
  authoritative: a frontend pass does not bypass Go validation or suppress backend errors.
  [ADR-0033 Zod validation](decisions/0033-frontend-zod-validation.md),
  [libraries](standards/libraries.md).

## Process decisions (owner-confirmed 2026-12-26)

- **Small behavioural fixes** are allowed as separate pull requests, including alongside
  refactoring work.

## Dropped from scope

- **Server/headless mode** — dropped from scope: not implemented and no longer planned. There is
  no `server` build tag; the build and CI contract is CGO-only (`CGO_ENABLED=1`; `!cgo` stubs
  compile for cross-platform unit tests only). The Wails v3 desktop app is the only runtime
  mode. [ADR-0001 Wails v3](decisions/0001-wails-v3.md),
  [ADR-0005 cgo audio boundary](decisions/0005-cgo-audio-build.md).
- **Multiple conversations, archive, conversation create/delete/rename/select and exchange
  move** — dropped by item 66 ([ADR-0028 one Lily dialogue and history](decisions/0028-one-lily-one-history.md)):
  Lily has one dialogue; old `lily.db` is left untouched and unavailable to the new schema.

## Left for the future (not blocking)

- **Vision (VLLM)**: screen and webcam capture; technology and dependencies open
  ([vision](features/vision.md)); not in the MVP.
- **Silent reply (ordinary turns)**: the arbiter gets a silent outcome and a prompt decides when
  an ordinary phrase needs no reply ([silent-replies](features/silent-replies.md)); not
  implemented. Barge-in explicit-stop `silence` is implemented by item 18 and
  [ADR-0034](decisions/0034-silence-barge-in-outcome.md).
- **Name trigger ("Лили", "Лилия" and derivatives)**: always answer when called by name; no
  trigger-word feature exists yet ([name-trigger](features/name-trigger.md)); not implemented.
- **Wake-word** in voice mode: future microphone-open trigger
  ([audio-pipeline](architecture/audio-pipeline.md#wake-word-future-not-in-mvp)); echo
  cancellation is done (23, 64); `bargeIn` defaults on (64); P3/P6 remain pending before
  hardware acceptance.
- **Future app tools** beyond the six built-in native tools (69) and the custom/MCP registries:
  none invented ([ADR-0006 app tools](decisions/0006-app-tools.md),
  [ADR-0035 native desktop tools](decisions/0035-native-desktop-tools.md)); a `Temp` audio spool
  stays optional (deletion, encryption, tests).
- **Linux desktop and macOS**: after the Windows version stabilizes.
- **Discord integration** (text and voice, DAVE): planned, not implemented; its assumed
  server/headless host was dropped from scope; the libraries are not yet a dependency
  ([discord](integrations/discord.md)); `edit_stream` and voice-control commands are future too.
- **OpenCode** subagent/app tool with its own dialogue window: planned, not implemented (14);
  owns its project selection (Lily has no project/workspace model); HTTP API auth scheme,
  version matrix and permissions need live verification
  ([opencode](integrations/opencode.md)).
- **Channel bindings API**: future contract only; no `channel_bindings` table exists in the
  single-dialogue schema; the integrations context and channel-bindings repository are planned
  ([persistence](architecture/persistence.md)).
- **Message queue for the single dialogue** (items 42 and 59): future, deferred without a
  timeline. Current behavior keeps rejecting or making unavailable new sends while generation
  is active; the old per-conversation queue design is obsolete. Display, storage, ownership and
  architecture are undecided ([message-queue](features/message-queue.md)).
- **Message undo/redo** of user edits and rollbacks: future, not implemented
  ([message-undo-redo](features/message-undo-redo.md)); separate from message actions (item
  43: Copy implemented; Retry and Edit planned).
- **Memory, tasks, future task titles and integrations** are separate later decisions; no task,
  project or memory feature exists and the sidebar has no placeholder entries
  ([ADR-0028 one Lily dialogue and history](decisions/0028-one-lily-one-history.md)).
- **Localization** (Russian i18n; English UI is current): future, feature doc only
  ([localization](features/localization.md)); implementation and architecture pending (47).
- **Small-model setting** for conversation auto-titles was withdrawn by item 66; a future
  auxiliary-model or task-title decision is separate (items 51 and 62;
  [small-model](features/small-model.md)). Manual rename (56) is withdrawn with the conversation
  object.
- **Onboarding setup wizard** for a missing LLM profile: deferred future work (53); the existing
  "open Engine profiles" hint stays.
- **TTS voice picker** (MVP free-text `ttsVoice`; a list when a provider exposes voices);
  **component tests** (Vitest planned; pure store modules run `node:test` in CI).

## Pending gates and unverified items

- **Voice hardware gates (P3/P6)**: owner-hardware verification of the combined progressive
  Sparse→Speex hybrid remains pending before hardware acceptance; only owner evidence changes a
  gate and Sparse-only trials do not verify the combined hybrid. The echo-dominance gate and
  its diagnostics were removed by item 68; the pending criterion remains that echo-only windows
  produce no VAD speech start and no STT request (items 23, 55, 64, 68). No hardware acceptance
  exists. Unverified scope, required evidence and consequence of failure:
  [echo-cancellation](architecture/echo-cancellation.md#verification-and-pending-gates),
  [testing-voice](standards/testing-voice.md#hardware-measurement-gates),
  [design/voice](design/voice.md#limitations-and-pending-gates).
- **Single-dialogue verification (item 66)**: automated Go build/tests/race/lint, temporary-file
  SQLite, fake-provider and coordinator tests, frontend pure-module tests, frontend build/lint
  and mock smoke passed; integration-tag bootstrap sources compile only. Native desktop, real
  providers, audio hardware and a user database were not verified; no manual single-dialogue
  UI/voice smoke run is recorded yet
  ([conversation-contracts](architecture/conversation-contracts.md#verification-and-pending-gates),
  [persistence](architecture/persistence.md#verification-and-pending-gates),
  [design/chat](design/chat.md#verification-and-pending-gates)).
- **MCP tools and instructions verification (item 67)**: automated checks cover configuration
  validation and redaction, trust/reload/revocation, dispatch binding, instruction settings,
  prompt composition and budget refusal, plus frontend pure modules; real third-party MCP
  servers (stdio and remote HTTP), native desktop UI smoke and real-provider tokenization remain
  unverified. Evidence and consequence:
  [settings-contracts](architecture/settings-contracts.md#verification-and-pending-gates),
  [design/settings](design/settings.md#verification-and-pending-gates).
- **Native desktop tools verification (item 69)**: automated Go tests cover tool bounds,
  workspace containment, argument validation and the tool pool access gate, source/name rules,
  opaque bindings and dispatch revocation with fake platform side effects; frontend pure
  tests cover the tools switch store, built-in catalog and clipboard disclosure. Real Windows
  clipboard, allowlisted application launch, system probe
  behavior and native desktop UI smoke remain unverified. Evidence:
  [contexts](architecture/contexts.md#verification-and-pending-gates),
  [conversation-contracts](architecture/conversation-contracts.md#verification-and-pending-gates),
  [runtime](architecture/runtime.md#verification-and-pending-gates),
  [design/settings](design/settings.md#verification-and-pending-gates).
- **External OpenCode authentication**: Bearer pairing token versus Basic
  `opencode:<password>`, and behaviour on 401, must be verified on a live server; self-launch is
  confirmed by claudian ([opencode](integrations/opencode.md)).
- **Frontend component/Vitest tests** are planned for every design surface (pure store modules
  have `node:test`; [testing](standards/testing.md)); the real-provider integration suite is
  manual only and never in CI
  ([testing-integration](standards/testing-integration.md)).
- **Open owner questions** (non-blocking):
  [vision](features/vision.md#mvp-status-and-open-questions),
  [name trigger](features/name-trigger.md#open-questions-owner),
  [silent replies](features/silent-replies.md#open-questions-owner),
  [message undo/redo](features/message-undo-redo.md#open-questions-owner),
  [localization](features/localization.md#open-questions-owner),
  [OpenCode server ownership](integrations/opencode.md#risks-and-revalidation-before-implementation).
  The UX and small-model questions were resolved (items 59–62); items 42 and 59 in their old
  per-conversation form are obsolete, with a future single-dialogue queue deferred; items 51,
  56 and 62 (conversation auto-titles and rename) were withdrawn by item 66.
- **Reply activity and speech policy (item 65)**: Go build/tests/`-race`/lint (including SQLite
  `-race`), frontend build/typecheck/lint and tests, mock browser checks and fake-voice Go
  end-to-end passed; SQLite migration and activity tests ran on temporary databases only, with
  no live database used. Real providers (distinct-channel, channel-less and multi-round tool
  callers), audio hardware and the native desktop shell remain unverified. Live UI after a
  terminal save failure may temporarily differ from a restored snapshot, and unknown future
  activity index versions are not losslessly preserved on rewrite
  ([conversation-contracts](architecture/conversation-contracts.md#verification-and-pending-gates),
  [audio-pipeline](architecture/audio-pipeline.md#verification-and-pending-gates),
  [design/chat](design/chat.md#verification-and-pending-gates),
  [ADR-0027 reply activity and provider-independent TTS](decisions/0027-reply-activity-and-provider-independent-tts.md)).
- **Other unverified facts**: none; the `omnivoice` PCM response is verified as chunked s16le
  24 kHz mono streaming ([ADR-0011 streaming TTS](decisions/0011-streaming-tts.md)).
- **Resolved earlier**: Silero VAD ONNX inputs/outputs and pinned checksum (11,
  [ADR-0005 cgo audio boundary](decisions/0005-cgo-audio-build.md)); `omnivoice` request fields
  (6); the audio resampler is covered by tonal and chunked tests (alias attenuation, latency,
  8000..384000 Hz — [audio-pipeline](architecture/audio-pipeline.md)).
