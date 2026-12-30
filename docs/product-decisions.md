# Owner decisions

Status: Current (agreed 2026-12-23; items 20–36 approved through 2026-12-26; items 37–62 approved
2026-12-27; items 63 and 64 approved 2026-12-28; item 65 accepted for planning and implemented
2026-12-30; item 66 accepted and implemented 2026-12-30; item 12 amended 2026-12-27 by ADR-0023 and
superseded by item 66; item 58 Chat placement amended by item 63; item 64 supersedes the
P6-before-default gate in items 13, 23, 45 and 55 for single-user preproduction)
Scope: owner-approved, excluded or deferred decisions by stable number (1–66; never reused).
Behavior and limits live in the linked architecture, standards and design documents; rationale in
the linked ADRs. Pending gates: [Pending gates](#pending-gates-and-unverified-items).

No blocking questions remain from 2026-12-23. Items 1–19 (except future items 1, 5, 9, 14) and
items 20–36 are implemented; item 12's 2026-12-27 amendment (ADR-0023) was superseded by item 66
(ADR-0028); item 64 implements the default barge-in on policy and progressive hybrid AEC for
single-user preproduction. Item 66 supersedes the conversation/container and queue/title parts of
items 11, 12, 41, 42, 51, 56, 59, 60 and 62, and the per-conversation schema/move parts of item 65;
the historical item texts below keep their rationale and carry supersession notes. Items 37–64
record the owner's answers to the 2026-12-27 UI/UX audit (Luno, two
rounds and four follow-up decisions), the 2026-12-28 composer follow-up and the 2026-12-28
preproduction policy change; each item states whether it is implemented, keeps the current
behavior, or is planned and not implemented. Implemented: items 40, 41 (superseded by 66), 43
(Copy), 44, 45 (Advanced settings group), 46, 48–50, 54, 55 (default flip, via item 64), 56
(withdrawn by 66), 57, 58, 59 (rejected by 66), 60 (single-dialogue marker), 61 (except
per-message Retry tied to item 43), 63 (Chat composer redesign and global LLM profile quick
selector, amending item 58's Chat placement), 64, 65 and 66, plus ADR-0026's voice capabilities,
message-scoped stop playback and conversational metering. Item 65 (ADR-0027) is implemented; its
agreed direction for external OpenCode tasks and result announcements remains deferred and its
undecided questions remain open. Item 66 (ADR-0028) replaced conversations with one Lily dialogue:
one `lily-dialogue.db`, one `000001_init.sql` schema, turn-based history with bounded keyset
pages, a separate context reader, global all-time usage with paged detail and per-message
attribution, a shared coordinator for text and STT turns, TTS independent of microphone state,
prohibited new sends while a reply is active (no send queue in this step; a future queue for the
single dialogue remains deferred without a timeline), no conversation titles/rename/list/archive/move, and a full sidebar shell reserved
for future tasks without placeholder entries. Remaining planned or future: item 43
(Retry/Edit), items 47, items 42/59 in a future single-dialogue queue (their per-conversation design
is obsolete), and 62 (small-model setting only if a future task/title object is decided),
memory and tasks as separate later decisions; conversation auto-titles/rename are withdrawn.
P3/P6 owner-hardware verification remains pending before hardware acceptance. The
[ADR-0019 echo-dominance gate](decisions/0019-echo-dominance-gate.md) is Shadow-only developer
instrumentation (off by default, never mutates frames, `EchoGateEnforce` rejected); under the
progressive hybrid its evidence is unsupported/zero and the gate stays off; P3/P6 pending before
hardware acceptance. `bargeIn` defaults to `true` for fresh and legacy-missing settings and an
explicit saved `false` is honored (item 64).

## Accepted decisions (items 1–19)

- **1 — VLLM, the "eyes" of the main model.** Future (not built): screen and webcam vision for the
  text-only main LLM; a future `vision` context and engine profile; MVP unchanged.
  [vision](features/vision.md).
- **2 — Frontend: TypeScript + React, Zustand, shadcn/ui, Tailwind CSS.** Implemented; Wails
  bindings + events. [frontend](standards/frontend.md),
  [ADR-0001 Wails v3](decisions/0001-wails-v3.md).
- **3 — SQLite from the start (not in-memory); settings and profiles stay JSON files.** Implemented;
  single-dialogue database `lily-dialogue.db`; channel bindings repository/table planned for a
  future integrations contract; voice spool also SQLite (15).
  [persistence](architecture/persistence.md).
- **4 — Secrets: `.env` + env vars; config via koanf.** Implemented; extended by the OS keyring
  (17): `process env > keyring > .env`. [settings-contracts](architecture/settings-contracts.md),
  [ADR-0009 profiles and secrets](decisions/0009-profiles-and-secrets.md).
- **5 — Discord: text + voice mandatory.** Planned, not implemented: `disgo` + `golibdave` +
  `opus-go`; `discordgo` rejected (no DAVE); assumed server/headless host dropped 2026-12-24.
  [discord](integrations/discord.md).
- **6 — `omnivoice`: OpenAI-compatible TTS `POST /v1/audio/speech`; no STT server.** Implemented as
  its own adapter (not the `openai` profile); `pcm` default streaming, `wav` one-shot; `voice`
  optional, empty default; two-state `denoise`/`preprocess_prompt` default `false` (22).
  [providers](architecture/providers.md), [ADR-0011 streaming TTS](decisions/0011-streaming-tts.md).
- **7 — Target OS: Windows now, Linux later; macOS not a priority.** Desktop only; MinGW/cgo,
  `onnxruntime.dll` shipped, malgo WASAPI shared mode. [runtime](architecture/runtime.md),
  [ADR-0005 cgo audio boundary](decisions/0005-cgo-audio-build.md).
- **8 — Audio is not stored as a whole.** MVP bounded memory buffers; a `Temp` audio spool optional
  future (deletion, encryption, tests, off by default); SQLite event spool separate (15).
  [audio-pipeline](architecture/audio-pipeline.md).
- **9 — OpenCode reference: claudian (Obsidian plugin) for API patterns.** Reference only, no code
  copied. [opencode](integrations/opencode.md).
- **10 — Voice UX reference: OpenAI voice mode.** Implemented: mic on/off (transcription-only),
  volume, hands-free barge-in (`bargeIn` originally default off = half-duplex, now default on per
  item 64; AEC 23; noise suppression 24),
  optional arbiter, streaming TTS, devices + mic meter (26), 300 ms auto-save.
  [voice](design/voice.md), [ADR-0011 streaming TTS](decisions/0011-streaming-tts.md).
- **11 — Voice pipeline MVP (cgo audio build).** Implemented: per-session VAD (ONNX Runtime); `!cgo`
  stubs for tests only (no `server` build tag). **Voice is ordinary chat**:
  `EnableMic()` is target-free (superseded in part by item 66: no conversation ID), `DisableMic()`
  never cancels reply/TTS/playback, standard `reply.*` events, empty STT transcript is no speech,
  no conversation creation path (item 66 removed new conversations and `create_conversation`);
  settings add `playbackVolume`, `ttsVoice`, `bargeIn`.
  [audio-pipeline](architecture/audio-pipeline.md),
  [ADR-0005 cgo audio boundary](decisions/0005-cgo-audio-build.md).
- **12 — App tools via function calling: the model creates conversations via `create_conversation`
  by context; ordinary text + voice chats.** Implemented: bounded tool loop + `ToolRegistry`,
  transient tool messages; future tools only via the registry. Amended 2026-12-27 (accepted;
  implemented): the complete current exchange moves atomically to the newly created conversation at
  successful tool execution, for text and voice; earlier messages stay in the origin and an empty
  origin is deleted
  ([ADR-0023 move active exchange on create_conversation](decisions/0023-move-exchange-on-create-conversation.md)).
  **Superseded by item 66 (ADR-0028):** `create_conversation`, its built-in registration and create
  callback, exchange moves and conversation targets are removed; the bounded tool loop and
  standalone custom-tool registry remain. [conversation-contracts](architecture/conversation-contracts.md),
  [ADR-0006 app tools](decisions/0006-app-tools.md).
- **13 — Barge-in + optional arbiter; originally headphones-first, now hands-free (AEC 23).**
  Implemented; `bargeIn` default `false` until P6 (superseded by item 64: default on); mic off
  never cancels reply/TTS/playback; empty
  STT transcript is `NoSpeechDetected`; no `arbiterProfileId` → immediate `yield`; outcomes
  superseded by 18. [barge-in](architecture/barge-in.md),
  [ADR-0007 barge-in arbiter](decisions/0007-barge-in-arbiter.md).
- **14 — OpenCode = future subagent/app tool with its own dialogue window; invoked by Lily's
  model.** Planned, not implemented: not an external turn driver; no harness of Lily's own;
  `BeginExternalTurn`/`ExternalTurn` removed; claudian is an API reference only (9).
  [opencode](integrations/opencode.md), [ADR-0006 app tools](decisions/0006-app-tools.md).
- **15 — Final-audit decisions.** Implemented: narrow `voice ↔ dialogue` port; negotiated
  playback; voice spool 256 + 768 SQLite (1024; **amended by item 66:** spool stores only
  `voice.state`, `voice.transcript` and `voice.interruption`; reply events bypass it); startup
  recovery; non-blocking `ReplyStream.Close()`; single `ToolRegistry`; `DefaultModelPatch`; mock
  excluded from production; ESLint 10 flat config; `onnxruntime.dll` shipped.
  [voice-contracts](architecture/voice-contracts.md),
  [ADR-0008 voice playback and event spool](decisions/0008-voice-playback-and-event-spool.md).
- **16 — Engine profiles managed in the app.** Implemented: versioned `profiles.json`
  (LLM/STT/TTS/decision), CRUD validated against descriptors, schema-driven params, no secrets;
  in-use profile deletion forbidden; changes apply on the next `Build`.
  [settings-contracts](architecture/settings-contracts.md),
  [ADR-0009 profiles and secrets](decisions/0009-profiles-and-secrets.md).
- **17 — Secrets in the OS keyring.** Implemented (Windows Credential Manager; non-Windows stub
  unavailable): `process env > keyring > .env`; write-only UI shows status only; unavailable keyring
  falls back to env/`.env`; old generic names/keyring entries not migrated or read for profiles
  (21); values never logged. [settings-contracts](architecture/settings-contracts.md),
  [ADR-0009 profiles and secrets](decisions/0009-profiles-and-secrets.md).
- **18 — Decision-model arbiter and barge-in outcomes.** Implemented: `decision` profile type /
  engine id `decisions` over the TypeSafe Jev `/decisions` choice API; error, timeout, low
  confidence or refusal → `yield`. `yield` cancels and batches phrases as separate user messages;
  `continue` queues and batches pending phrases at natural reply end (barge-in pending phrases, not
  a message send queue); `retort` adds a transient system-prompt directive (never stored).
  [barge-in](architecture/barge-in.md),
  [ADR-0010 decision-model arbiter](decisions/0010-decision-model-arbiter.md),
  [ADR-0012 decision context budget](decisions/0012-decision-context-budget.md).
- **19 — `config.json` is scalar only.** Implemented: only `dbPath` and `logLevel`; legacy
  `engines.*`/`arbiterProfileId` ignored; no migration from legacy config; missing config file not
  an error. [runtime](architecture/runtime.md),
  [ADR-0009 profiles and secrets](decisions/0009-profiles-and-secrets.md).

## Accepted decisions (items 20–36)

- **20 — Streaming TTS mandatory; `pcm` default.** Implemented: `omnivoice` streams s16le 24 kHz
  mono PCM in real time (disconnect aborts), `wav` one-shot; `speed` 0.25–4.0 optional; chunks play
  incrementally via optional `StreamingSynthesizer`; bounded by cancellation, 60 s idle timeout,
  optional `WithTimeout`. [providers](architecture/providers.md),
  [ADR-0011 streaming TTS](decisions/0011-streaming-tts.md).
- **21 — Derived profile secret references.** Implemented: no stored/edited `secret_ref`; derived
  `LILY_<TYPE>_<ID>` (e.g. `llm/openai-main` → `LILY_LLM_OPENAI_MAIN`); ID pattern
  `^[A-Za-z0-9][A-Za-z0-9_-]{0,63}$`; collisions rejected; old `secret_ref` ignored; old generic
  names/keyring entries not migrated or read. [engines](architecture/engines.md),
  [ADR-0009 profiles and secrets](decisions/0009-profiles-and-secrets.md).
- **22 — Boolean profile params two-state.** Implemented: plain JSON booleans, unset = `false`, no
  tri-state/pointer, no "server default"; adapters send booleans explicitly; UI switch defaults
  `false` and always sends a boolean. [engines](architecture/engines.md),
  [ADR-0009 profiles and secrets](decisions/0009-profiles-and-secrets.md).
- **23 — AEC always on: hands-free barge-in with vendored SpeexDSP 1.2.1.** Implemented; `bargeIn`
  default `false` until P6 (superseded by item 64: default on for fresh and missing settings,
  explicit saved `false` honored; progressive Sparse→Speex hybrid runs in normal Lily with no
  flag); item 24 adds the only user DSP controls; AEC runs whenever the mic is enabled, independent
  of `bargeIn`/state.
  [ADR-0019 echo-dominance gate](decisions/0019-echo-dominance-gate.md) is Shadow-only developer
  instrumentation (off by default, never mutes, `EchoGateEnforce` rejected, P3/P6 pending before
  hardware acceptance; hybrid evidence unsupported/zero so the gate stays off under the hybrid).
  [echo-cancellation](architecture/echo-cancellation.md),
  [ADR-0013 echo cancellation](decisions/0013-echo-cancellation.md).
- **24 — Noise suppression toggle + dB level (only user DSP controls).** Implemented:
  `noiseSuppression` (default `true`), `noiseSuppressionDb` (0..40 dB, default 15, step 1; out of
  range → `ErrInvalidNoiseSuppressionDb`); no tuning knobs; off bypasses preprocessor suppression
  while AEC keeps running; under the progressive hybrid it affects the Speex path only, not Sparse
  until handoff (potentially indefinitely; item 64); legacy files load `true`/15.
  [echo-cancellation](architecture/echo-cancellation.md),
  [ADR-0013 echo cancellation](decisions/0013-echo-cancellation.md).
- **25 — LLM context-window budget for chat history.** Implemented: `openai` LLM profile optional
  `context_window` (default 16384 as form prefill only; absent/unset = **no trimming**).
  `conversation/app` trims stored history by whole units (newest → oldest; newest must fit), never
  the transient tool-call tail, fails `ErrContextBudgetExhausted` when it does not fit; Settings
  blocks `maxTokens` above a quarter of the window. **Amended by item 66:** the same policy is
  applied by the separate lightweight context reader over bounded completion-only groups; it never
  loads the whole history or the dialogue aggregate. [conversation-contracts](architecture/conversation-contracts.md),
  [ADR-0014 LLM context budget](decisions/0014-llm-context-budget.md).
- **26 — Audio devices, mic level monitor, output volume.** Implemented: device IDs are opaque
  strings (empty = default, ≤ 256 runes, `ErrInvalidAudioDevice`); capture failure user-visible (no
  silent fallback); playback failure retries once with default; input applies next `EnableMic`,
  output next voice reply, volume immediate; monitor `voice.micLevel` ~10 Hz, ephemeral.
  [audio-pipeline](architecture/audio-pipeline.md),
  [ADR-0015 audio devices and mic monitor](decisions/0015-audio-devices-and-mic-monitor.md).
- **27 — Settings UX/IA refresh.** Implemented: wider column (896 px), tabs Model/Audio/Voice/Engine
  profiles (extended by item 45 to Model/Audio/Voice/Advanced/Engine profiles), advanced arbiter
  prompts collapsed, sticky save footer; no new npm dependencies; Engine profiles stays mounted so
  drafts and secrets survive; 300 ms auto-save unchanged.
  [design/settings](design/settings.md), [frontend-state](standards/frontend-state.md).
- **28 — Sound tags hidden only in chat display.** Implemented: UI-only hiding in assistant text;
  stored text, `reply.*`, LLM history and TTS input verbatim; tags from `Capabilities.SoundTags`;
  unconditional, case-insensitive; partial trailing tag hidden while streaming; blank-after-hiding
  terminal message shows raw text. [design/chat](design/chat.md),
  [providers](architecture/providers.md).
- **29 — Dialogue statistics scope.** Implemented: every assistant reply keeps `message_stats`
  (failed/cancelled included, legacy none); new supporting context `usage` with append-only ledger
  `usage_records`, one record per metered call (LLM step, tool, arbiter, STT, TTS) with kind,
  attribution, snapshot, outcome, timing, quantities, pricing snapshot, cost; views **Overall**
  (per-kind rows, no sums across units) and per `(kind, profileId, model)`; numbers/names only (no
  message text, no audio, local DB). **Amended by item 66:** usage is global across the whole
  dialogue lifetime (all-time summary, no conversation scope/attribution), with bounded paged
  detail and retained per-message attribution. [statistics](architecture/statistics.md),
  [ADR-0016 dialogue statistics](decisions/0016-dialogue-statistics.md).
- **30 — Cost estimation.** Implemented: optional price params per kind on the profile; USD per 1M
  tokens (LLM/decision), USD per audio minute (STT), USD per 1M input characters (TTS; audio-minute
  pricing P2); **USD only** (no conversion; currency change P2); unset = unpriced (never $0), `0` =
  free; prices and model snapshotted per record, so edits never rewrite history; integer micro-USD,
  always an estimate; tools never billable. [statistics](architecture/statistics.md),
  [ADR-0016 dialogue statistics](decisions/0016-dialogue-statistics.md).
- **31 — Statistics UI (amended by 32: chart-led, resizable, `recharts`).** Implemented:
  assistant-bubble hover/focus meta line (failed/cancelled included) with known segments only,
  expanding inline; collapsible right panel shows Overall and per-profile views, collapsed by
  default, open state session-only; composer context-occupancy ring opens the panel with **Overall**
  selected; no live counters while streaming; unknown "—" or hidden, never 0.
  [design/statistics](design/statistics.md),
  [ADR-0016 dialogue statistics](decisions/0016-dialogue-statistics.md).
- **32 — Statistics panel charts and resize.** Implemented (owner-approved 2026-12-24): chart-led,
  resizable panel; `recharts` ^3.11.3 (MIT) + shadcn Charts; resizable from the left edge (default
  360 px, min 320 px, max 640 px and container − 360 px; normal/shrink/overlay modes;
  drag/keyboard/double-click; session-only width); charts `role="img"` + `aria-label`; honesty rules
  unchanged. [design/statistics](design/statistics.md),
  [ADR-0016 dialogue statistics](decisions/0016-dialogue-statistics.md).
- **33 — Journal window + logging rework.** Implemented (owner-approved 2026-12-25): separate Wails
  window `/journal.html` reads the rotating log with a recording-level control; no debug console;
  one shared level for file and stderr in `config.json` `logLevel` (`LILY_LOG_LEVEL` overrides and
  locks); fresh install `debug`; file JSON Lines, stderr text; 25 MiB cap; Wails' own logger
  discarded (accepted trade-off: its warnings/errors silent); live level changes; sidebar `Journal`
  + `Ctrl+Shift+L`; UI polling, no new Wails events; no clear/truncate.
  [journal](architecture/journal.md),
  [ADR-0017 journal window and JSONL log](decisions/0017-journal-window-and-jsonl-log.md).
- **34 — TTS phrase length limit.** Implemented (owner-approved 2026-12-26): user setting (default
  120 runes, range 20..1000, slider step 10) replacing the fixed 40-rune limit; read once per reply;
  read error falls back to 120 with a warning; single-limit `SentenceSplitter` (first sentence
  boundary at or beyond the limit, crossing sentence whole, no comma/space or hard cut, `Flush()`
  emits remainder); short replies voiced at reply end.
  [audio-pipeline](architecture/audio-pipeline.md),
  [ADR-0018 TTS phrase limit](decisions/0018-tts-phrase-limit.md).
- **35 — Per-message statistics in the statistics panel.** Implemented (owner-approved 2026-12-26):
  **Messages** block, one accordion per message (text and statistics) for all metered kinds, in both
  profile views and Overall; decision calls grouped per interrupted assistant reply, raw response
  JSON (≤ 64 KiB, no prompt/state/message text) stored in `usage_records.detail_json`, amending the
  ADR-0016 privacy wording; `message_id` attributed for all kinds (TTS → reply, STT → user message
  via deferred attribution, decision → interrupted reply). [statistics](architecture/statistics.md),
  [ADR-0020 per-message statistics](decisions/0020-per-message-statistics.md).
- **36 — Lively chat rendering: reasoning/tool-call artifacts, Markdown, font, motion.** Implemented
  (owner-approved 2026-12-26): persisted reasoning ("thinking") and generic tool-call cards (no
  skills concept); `preserveThinking` (default true; explicit false kept) gates history reasoning
  replay; Markdown after the TTS sound-tag filter (GFM, URL allowlist); Onest variable font
  (Inter/Geist rejected); CSS-only motion, `prefers-reduced-motion`; owner-approved frontend deps
  (ADR-0022). [conversation-contracts](architecture/conversation-contracts.md),
  [ADR-0022 lively chat rendering](decisions/0022-lively-chat-rendering.md).

## Accepted decisions (items 37–64, UI/UX audit 2026-12-27, follow-ups 2026-12-28)

- **37 — Persona comes from the user's prompt; the UI imposes none.** Accepted (principle; no UI
  change): Lily's character and persona are defined by the user's prompt; the interface adds no
  personality of its own. [design/ui-ux](design/ui-ux.md#ux-principles),
  [design/settings](design/settings.md#model-tab).
- **38 — Keep the purple accent; interface density unchanged.** Accepted (status quo): the
  `primary` purple accent stays; the owner has no density preference, so the current density stays.
  [design/ui-ux](design/ui-ux.md).
- **39 — Per-message statistics stay hover/focus-revealed.** Accepted (status quo): assistant-bubble
  meta and detail stay hidden until hover/focus, as implemented (31); no always-visible variant.
  [design/chat](design/chat.md#per-reply-statistics).
- **40 — Statistics panel stays on-demand; the context ring toggles it.** Accepted; implemented:
  the panel stays collapsed by default and session-only (32) and the first statistics screen
  content is unchanged (tokens and breakdown). The composer context-occupancy ring toggles the
  panel closed/open (`aria-expanded`, `aria-controls="stats-panel"`, label action `Open
  statistics`/`Close statistics`): while closed it opens the panel with **Overall** selected,
  while open a click closes it. Closing from the panel does not steal focus from a control that
  stays mounted. [design/statistics](design/statistics.md),
  [design/chat](design/chat.md#context-occupancy-ring).
- **41 — Conversation deletion requires confirmation.** Accepted; implemented, **withdrawn by item
  66** (conversations and the list are removed; there is nothing to delete). Historical behavior:
  deleting a conversation asked for confirmation first (Radix alert dialog; an accepted exception
  to "minimum of modals"): `Delete conversation?`, description `Delete "<title>"? This cannot be
  undone.`, `Cancel` focused by default, destructive `Delete`; Esc dismissed and focus returned
  to the row's delete button. The historical reason-for-confirmation UX rule no longer applies.
  [design/chat](design/chat.md), [design/ui-ux](design/ui-ux.md#ux-principles).
- **42 — Send the next message while a reply streams; queued messages wait.** Accepted as a
  future plan; **its per-conversation queue form is obsolete under item 66** (ADR-0028) and the
  feature is deferred for the single dialogue without a timeline. Owner clarification: while
  generation is still active, new sends stay prohibited (rejected/unavailable) until a queue is
  implemented; a future queue was not rejected forever. Architecture, display and storage for a
  single-dialogue queue remain undecided ([message queue](features/message-queue.md)).
- **43 — Message actions: Copy, Retry, Edit.** Accepted; Copy implemented, Retry and Edit planned,
  not implemented. Per-message Copy exists on user and assistant bubbles: it copies user plain
  text or the assistant's visible text (sound tags hidden, as displayed), is revealed on hover or
  focus and always on touch, shows `Copy` → `Copied` or `Copy failed` with sr-only status, and uses
  the shared clipboard helper with Wails fallback. Retry and Edit remain planned UI work.
  Message-level undo/redo of user edits and rollbacks is a separate future feature, feature doc
  only for now ([message undo/redo](features/message-undo-redo.md)).
  [design/chat](design/chat.md#message-thread).
- **44 — Reasoning blocks collapsed by default.** Accepted; implemented with 57: reasoning blocks
  start collapsed and never auto-open, manual click only, streaming or settled (36 defined the
  cards themselves). Presentation superseded by item 65 (2026-12-30): the activity summary and
  entries replace the cards; collapsed-by-default and manual-open remain for summary/entries.
  [design/chat](design/chat.md#reply-activity).
- **45 — Advanced settings group; interrupting Lily counts as a new message.** Accepted; the
  Advanced settings group is implemented: five tabs Model/Audio/Voice/Advanced/Engine profiles.
  Advanced holds Generation parameters and Interruptions (the voice barge-in switch, Decision model
  and the collapsible Decision and retort prompts disclosure with invalid prompts discoverable via
  Review prompts). Model keeps the LLM profile, context window, preserve reasoning and system
  prompt; Voice keeps STT/TTS profiles, TTS voice, phrase limit and noise suppression. Model and
  Advanced edits save as one grouped `UpdateDefaultModel` write with validation dots on Voice and
  Advanced and a Model Max tokens context cue linking to Advanced; an empty LLM profile is valid
  on a fresh install. No new interruption preference exists; the default interruption behavior is
  that interrupting Lily counts as a new message when barge-in is on (no Decision model selected
  stops Lily and treats speech as a new message; 55 confirms default barge-in on). The `bargeIn`
  implementation default stayed `false` until the echo fix and P6 hardware verification (55,
  [Pending gates](#pending-gates-and-unverified-items)); superseded by item 64: default on for fresh
  and legacy-missing settings, explicit saved `false` honored.
  [design/settings](design/settings.md#advanced-tab),
  [design/voice](design/voice.md#barge-in-and-interruption).
- **46 — Engine profile editing in a modal dialog.** Accepted; implemented: editing an engine
  profile opens a controlled Radix dialog in the main window (accepted exception to "minimum of
  modals"), while adding stays inline and delete confirmation stays inline. Creating a profile
  transitions into the edit dialog with "Profile saved."; saving an edit keeps the dialog open with
  "Profile saved."; Cancel/Close/Esc discard only unsaved profile fields while API-key Set/Clear
  remain immediate, persisted operations independent of the dialog. Outside dismissal is
  prevented; pending profile save or key mutations block dismissal and duplicate submits; focus is
  trapped and restored to the trigger; a reload-after-save error stays local with Retry repeating
  only the reload. [design/settings](design/settings.md#engine-profiles-tab).
- **47 — Russian localization.** Accepted; planned, not implemented: the UI needs Russian; the
  English UI stays until i18n is built. Feature doc only for now: implementation and architecture
  are decided later ([localization](features/localization.md)).
  [design/ui-ux](design/ui-ux.md#ux-principles).
- **48 — Voice can be disabled in settings; enabled by default.** Accepted; implemented:
  `microphoneEnabled` and `lilyVoiceEnabled` are independent persistent settings, both enabled by
  default (legacy files missing them load `true`; explicit `false` preserved), exposed in Settings
  → Voice `Voice controls`, published in a lock-free snapshot and enforced at the backend
  (`AudioPreferences`/`ApplyVoicePreferences`, fail-closed; off gestures stop capture/playback
  immediately, reconcile after successful writes). Scope resolved by 54 and
  [ADR-0026](decisions/0026-voice-capabilities-playback-suppression-and-metering.md).
  [design/voice](design/voice.md#level-meter-and-settings-capabilities),
  [design/settings](design/settings.md#voice-tab).
- **49 — Live signal-level visualization during conversation.** Accepted (desirable, unobtrusive);
  implemented: a calm non-clickable `aria-hidden` input-level meter, shown only during confirmed
  capture with the microphone capability on — the destructive dashed `VoiceDashedLevelMeter` (dot +
  horizontal dashed meter, static gradients, no pulse) inline in the Chat composer control row and
  the solid-bar `VoiceLevelMeter` in the expanded Settings voice panel; the capture
  pipeline publishes `voice.micLevel` automatically (single publisher, ADR-0026) and the meter
  components subscribe locally (shared ref-counted hook). Chat placement updated by 63.
  [design/voice](design/voice.md#level-meter-and-settings-capabilities).
- **50 — Immediate stop-playback button for Lily's speech.** Accepted (desirable); implemented:
  `Stop playback` in the voice controls (inline Chat composer control row or expanded Settings
  panel) appears while `playbackMessageId` is set and calls
  message-scoped `VoiceService.StopPlayback`, silencing the current assistant speech without
  cancelling generation, emitting `reply.cancelled` or disabling the mic; the turn stays
  `Thinking…` until the reply finishes (new `PlaybackStopped`/`ReplyFinished` transitions).
  Failures use the dismiss-only `voice.stopPlayback` error.
  [design/voice](design/voice.md#stop-playback).
- **51 — Conversation auto-titles via a future small-model setting.** Accepted (future), **withdrawn
  for conversations by item 66**: there is no conversation object or title; titles for future
  tasks are a separate later decision. Historical: a "small model" settings option was to pick an
  LLM model for auxiliary tasks such as auto-titling conversations; not implemented. Manual rename
  (56) is also withdrawn by item 66. [small model](features/small-model.md),
  [design/chat](design/chat.md).
- **52 — Answer presentation stays chat bubbles.** Accepted (status quo): Lily's answers keep the
  current chat-bubble presentation; free-form document styling is rejected for now.
  [design/chat](design/chat.md#message-thread).
- **53 — Onboarding setup wizard deferred.** Accepted (deferred, not planned now): no setup wizard
  for a missing LLM profile; the existing "open Engine profiles" hint stays. Future work, not an
  open question. [design/ui-ux](design/ui-ux.md#known-limitations-and-ux-backlog),
  [design/settings](design/settings.md#model-tab).
- **54 — Two separate voice-disable settings.** Accepted; implemented: two independent persistent
  toggles in Settings → Voice `Voice controls` — `Microphone` (voice input; hint "For voice input.
  When off, the microphone button and input level meter are removed.") and `Lily's voice` (TTS
  playback; hint "For speaking replies aloud. Voice input keeps working when off."); both
  disabled = plain text UI; both enabled by default. Edits flush immediately; off gestures stop an
  active/connecting capture or current playback without waiting for the save; failed saves stay
  retryable in the footer; backend enforcement fails closed and silent turns still stream/persist
  without TTS. The voice mic control manages the current capture session, not the global
  permission; technical unavailability is distinguished from user disable (reason shown at the
  disabled control); the Audio tab disables the input select/meter with `Microphone is off in
  Settings → Voice.`. Enabling the mic stays available only in Chat (target-free after item 66);
  Settings can stop an already active capture session. Chat placement updated by 63.
  [design/voice](design/voice.md#level-meter-and-settings-capabilities),
  [design/settings](design/settings.md#voice-tab).
- **55 — Default barge-in on; echo fix is the implementation dependency.** Accepted (pending P6
  gate): the default is barge-in on (interrupting Lily counts as a new message; arbiter and
  interruption controls are in Advanced, 45, implemented; no new interruption preference exists).
  Implementation dependency, not an owner question: `bargeIn` default was `false` until the
  echo-cancellation fix (in progress) and the P6 hardware verification pass; superseded by item 64
  for single-user preproduction: progressive hybrid AEC ships in normal Lily immediately with no
  flag, `bargeIn` defaults on for fresh and legacy-missing settings, and an explicit saved `false`
  is honored. P3/P6 remain pending before hardware acceptance; ADR-0026 adds no interruption
  preference ([Pending gates](#pending-gates-and-unverified-items)).
  [design/voice](design/voice.md#limitations-and-pending-gates),
  [echo-cancellation](architecture/echo-cancellation.md).
- **56 — Manual conversation rename.** Accepted; implemented, **withdrawn by item 66**: conversations
  and conversation-scoped titles are removed (`RenameConversation` and the inline editor are
  gone). Historical: trimmed 1..200 runes, `updatedAt` update, inline accessible editor and
  optimistic reorder. Auto-titles were tied to the same object (51, 62).
  [design/chat](design/chat.md).
- **57 — Reasoning blocks and tool-call cards only on manual click.** Accepted; implemented:
  reasoning blocks and tool-call cards start collapsed and are shown only by manual click — no
  auto-open while streaming and no auto-collapse or status-driven open state. Resolves the 44
  clarification. Presentation superseded by item 65 (2026-12-30): the activity summary line and
  entries replace the cards with the same manual-open rule.
  [design/chat](design/chat.md#reply-activity).
- **58 — One voice surface owned by the main window at the composer.** Accepted (Luno design
  recommendation, 2026-12-27); implemented 2026-12-28; **Chat placement superseded by item 63
  (2026-12-28)**: the Chat voice control is now inline in the composer control row (`Dictate`/`Stop`
  action pill, destructive dot + dashed level meter, single status region, connecting/cancelling/
  stopping states, `Stop playback`, errors below the row), with no separate panel above the
  composer and no `beforeComposer` slot; the Settings `bottomPanel` is unchanged. No voice elements
  in the chat header. `App` owns one `VoicePanel` passed to Chat via `voiceControl` and Settings
  via `bottomPanel` above the save footer outside scrolling content (also rendered in loading and
  `settings.load` error branches). In Settings the panel keeps its `Mic on`/`Mic off` toggle
  (`aria-pressed`), solid meter, existing compact/wrap rules and visibility only while a voice
  session is active, connecting or needs attention (hidden when mic off and inactive), and cannot
  enable new capture. Full-width `ErrorNotice`s below the voice controls (`voice.status` Retry,
  `voice.runtime` dismiss, `voice.stopPlayback` dismiss, no duplicate live announcements). Mic
  on/off and Lily speaking are independent; `Stop playback` stops TTS without cancelling generation
  or disabling the mic. The composer lost the old `MicButton` and the header lost `VoiceIndicator`.
  Does not change the P6 gate for `bargeIn` (55); the default-flip part is superseded by item 64
  (`bargeIn` defaults on; P3/P6 remain pending before hardware acceptance).
  [design/voice](design/voice.md#voice-panel), [design/ui-ux](design/ui-ux.md#voice-panel-implemented),
  [ADR-0026](decisions/0026-voice-capabilities-playback-suppression-and-metering.md).
- **59 — Queued-message display and behavior.** Accepted (Luno, 2026-12-27) for the historical
  per-conversation queue; **the per-conversation design is obsolete under item 66** (ADR-0028)
  and no queue UI exists currently. A future single-dialogue queue is deferred without a timeline;
  its display/behavior (including whether the old queue strip, pause/resume and storage rules
  survive adaptation) is undecided. Owner clarification: new sends remain rejected/unavailable
  while generation is active until such a queue is implemented
  ([message queue](features/message-queue.md)).
- **60 — Background generation marker in the sidebar and Settings.** Accepted (Luno, 2026-12-27);
  implemented. **Revised by item 66:** the conversation list is gone, so the single static
  incomplete-ring marker remains on the `Chat` nav item in Settings while any reply is generating
  (tooltip `Generating reply`, accessible description, polite status). Historical: non-active
  conversation rows showed the same marker and tracked generating conversations per conversation;
  no pulse, token counter, completion badge or unread marker. [design/ui-ux](design/ui-ux.md#cross-screen-states),
  [frontend-state](standards/frontend-state.md).
- **61 — Error wording: localizable explanation, expandable `Details`, `Retry` where applicable.**
  Accepted (Luno, 2026-12-27); implemented, with one residual noted below. Shared frontend
  `UiFailure` closed operation set maps failures to English explanation + action copy and never
  guesses a cause from provider text; unknown/foreign operations use generic wording. The optional
  diagnostic keeps only an original message string (no objects, stacks, causes or metadata),
  capped at 2048 code points; `ErrorNotice` shows the copy plus a native `Details` `<pre>` only
  when a real diagnostic exists, plain text with no Markdown, HTML, active links or provider-text
  translation. `Retry`/`Dismiss` are caller-owned, and `role="none"` is used inside ancestor live
  regions so no error is announced twice. One error, one primary place: a specific reply failure
  lives under that message (`reply.generate`) with session-only diagnostics keyed by message id
  that survive reconcile (and exchange moves before item 66) and are cleaned with the message;
  historical failures are generic with no `Details`; there is no fake `Retry` (real message
  `Retry` is deferred to item 43). Message-less failures stay in the chat banner; banner `Retry`
  exists only for read operations (history loads; list loads before item 66), never mutations or
  send; retained
  sends show a composer notice with no `Retry`. Settings load/footer use the policy with Retry for
  the refresh or only failed fields; profile list load/reload (`profiles.load`) has a reload-only
  `Retry` (including the local reload-after-save error in the edit dialog, which never resubmits the
  save); profile save (`profiles.save`) and delete/in-use (`profiles.delete`) show `Details` and no
  `Retry` button because the Save/Create or Delete action remains; secret set/clear failures are
  local `ErrorNotice`s with `Retry` only while the input/key still allows meaningful repetition;
  client/field validation stays inline; audio devices/monitor/volume errors stay local with local
  Retry; statistics summary and Messages block have separate local Retry; voice runtime errors
  are dismissible, a failed status fetch is the only voice error with Retry, and failed stop
  playback uses the dismiss-only `voice.stopPlayback` operation ("Could not stop Lily's speech." /
  "Try again from the voice controls."); the mic control carries no raw error title. Journal viewer
  init/read/level/location errors use the policy while log records stay
  technical and verbatim; startup shows the policy with no Retry. `Stop` is a status, not an error.
  Residual: per-message `Retry` awaits item 43. Explanation strings are English now and prepared
  for future translation; provider diagnostic text is not.
  [design/ui-ux](design/ui-ux.md#errors-and-feedback),
  [design/chat](design/chat.md#message-thread),
  [design/voice](design/voice.md#errors).
- **62 — Small model setting and conversation auto-title policy.** Accepted (Luno, 2026-12-27);
  planned, not implemented, **withdrawn as a conversation-title policy by item 66** (no
  conversation object/title). Historical decided shape: optional `Small model` selector in
  Settings → Model, under the main LLM profile; default `Off`; options existing `llm` profiles;
  scope only conversation auto-titles; one background request after the first successfully
  completed exchange; title policy and `Conversation title` usage purpose; manual rename won.
  Those title rules no longer apply; any future task title/auxiliary-model decision is separate
  ([small model](features/small-model.md)).
- **63 — Chat composer redesign and global LLM profile quick selector.** Accepted (owner follow-up,
  2026-12-28); implemented. Supersedes item 58's Chat placement. The composer is a rounded input
  card with a borderless auto-growing `Textarea` (`#chat-composer`, aria-label Message, 40 px min /
  160 px max, width-aware resize) and an embedded 40×40 Send button on the right; there is no
  attachment control. A wrapping control row below holds the inline Chat voice control on the left
  and `ContextIndicator` + a global LLM profile selector on the right with a transient `Applying
  profile…` hint; voice errors render full-width below the row. The Chat voice control is a pill
  `Dictate` action (accessible name `Dictate — turn microphone on`, disabled reasons in title and
  aria description) / destructive recording-styled `Stop` pill (accessible name `Stop — turn
  microphone off`, no `aria-pressed`; Settings keeps its `Mic on`/`Mic off` toggle with
  `aria-pressed`), plus the destructive dot + dashed `VoiceDashedLevelMeter` (aria-hidden, ~10 Hz
  from `voice.micLevel`, local shared hook, no new backend events). Connecting/cancelling are
  neutral loader pills (`Cancel microphone connection` / `Cancelling microphone connection…`);
  stopping keeps the disabled destructive `Stop` pill with `Stopping…`; one polite status region
  carries the cycle label, optional interruption line and `Stop playback` (only while
  `playbackMessageId` is set); focus restore on a disappearing `Stop playback` moves to the mic
  pill, then voice root, then `#chat-composer`/`settings-content`. The Settings `bottomPanel` voice
  panel is unchanged. The global LLM profile selector is a Radix `Select` (`aria-label="LLM
  profile"`, `llm` profiles only, label `model.trim() || id`, disabled/placeholder states for
  loading/unavailable/empty/missing) that updates the global default LLM profile through the
  existing `SettingsService.UpdateDefaultModel` path and the existing serialized settings queue with
  immediate flush (no backend/API/schema change; applies to the next reply/voice turn). Switch state
  is optimistic and separate from committed settings (`profileSwitch` pending/target/failedTarget/
  error); rapid switches are allowed and the latest request alone settles visible state; effective
  args priority is pending → in-flight → failed → unrefreshed successful overlay → committed
  (prompt and nullable params preserved, stop copied). A target-profile quarter-window conflict
  with current Max tokens is blocked before queuing with an inline dismiss-only `role="alert"`
  notice; a failed write rolls back to the committed selection, shows an inline `settings.save`
  `ErrorNotice` with `Retry`/`Dismiss`, and cleans up matching failed/queued default-model edits
  while preserving unrelated pending fields/explicit profile ids; a successful write with a failed
  refresh keeps committed selection and an unrefreshed overlay until refresh/load; later
  non-selector successful writes clear settled selector failures. While a switch is pending, Chat
  blocks new text submission (Send disabled, Enter ignored, draft preserved, visible `Applying
  profile…` hint) and starting a new mic capture (`Dictate` disabled), while active capture/Stop,
  `Stop playback`, Settings actions and already-running turns stay usable; an ongoing capture may
  still produce a voice turn that reads the old backend profile at turn start (accepted race, no
  backend coordination). Settings → Model shows the effective pending profile; prompt/param edits
  during pending carry the target, and an explicit Settings profile choice wins and saves without
  silent rewrite. `voice.stopPlayback` action copy is "Try again from the voice controls." The
  mock seeds a second LLM profile `openai-fast` (`gpt-4.1-mini`, 16384 context window) for selector
  smoke; frontend tests cover the pure selector/profile-switch rules (`profileSwitch.test.ts`,
  `llmProfileSelector.test.ts`).
  [design/chat](design/chat.md#composer), [design/voice](design/voice.md#voice-panel),
  [design/ui-ux](design/ui-ux.md#voice-panel-implemented),
  [frontend-state](standards/frontend-state.md#settings-draft-and-autosave),
  [settings-contracts](architecture/settings-contracts.md#settings-validation-and-update-semantics).

- **64 — Preproduction default barge-in on and progressive Sparse→Speex hybrid AEC.** Accepted
  (owner, 2026-12-28) for single-user preproduction; supersedes the P6-before-default gate in items
  13, 23, 45 and 55. Progressive Sparse→Speex hybrid echo cancellation runs in normal Lily
  immediately with the microphone, with no feature flag or switch: Sparse and Speex run in
  parallel; Sparse starts with 40 ms of prior history, its available range grows by 10 ms frames
  up to 300 ms, and lag is refined at sample resolution (not quantized to 10 ms); Speex runs raw
  with the default 60 ms filter / 10 ms guard tuning;
  output hands off from Sparse to Speex 2 s after calibration or realignment and completes with an
  80 ms fade. `Reset` restarts the progressive cycle; a reference discontinuity clears Sparse
  history but not the handoff state or the Speex state. Noise suppression affects the Speex path
  only, not Sparse until handoff, potentially indefinitely. `bargeIn` defaults to `true` for fresh
  and legacy-missing settings; an explicit saved `false` is honored (half-duplex). P3/P6
  owner-hardware verification remains pending before hardware acceptance on the combined hybrid;
  Sparse-only trials do not verify the combined hybrid. Hybrid echo evidence is unsupported/zero,
  so the [ADR-0019 echo-dominance gate](decisions/0019-echo-dominance-gate.md) stays off (Shadow
  off) and `EchoGateEnforce` stays rejected; valid mixed evidence remains open; `Stats()` reports
  Speex only; no automatic microphone opening exists. Only owner evidence changes a gate.
  [echo-cancellation](architecture/echo-cancellation.md),
  [ADR-0013 echo cancellation](decisions/0013-echo-cancellation.md),
  [testing-voice](standards/testing-voice.md#hardware-measurement-gates).

## Accepted decision (item 65, implemented 2026-12-30)

- **65 — Reply activity index, compact action UI and provider-independent TTS.** Accepted
  (owner, 2026-12-30) and implemented 2026-12-30 after independent review PASS (final integrated
  SQLite schema passed Chisa review). Effective behavior: a versioned ordered activity index
  persists atomically on assistant messages; migration 6 is SQL-only and replaced the draft
  nullable `activity_json` before it was ever applied: v5 `tool_calls_json` is strictly converted
  into `STRICT` `message_tool_calls` rows preserving opaque arguments/result (not necessarily
  JSON) and the old column is dropped; `messages.activity_version` is nullable (`NULL` = legacy,
  no backfill); `message_activity_rounds` and `message_activity_entries` are `STRICT` tables with
  foreign keys to the message, round and tool call, restored through typed rows with no JSON
  codec. Malformed containers, unknown/duplicate keys or invalid records abort the migration
  transaction (and startup) leaving the original v5 data intact; Down is test-only and loses
  activity; positions are stable append/update-only (reorder unsupported). Rationale: typed
  columns and foreign keys enforce artifact shape at the storage boundary without a JSON codec,
  and a strict one-time conversion fails closed instead of silently dropping unknown or duplicate
  v5 fields. Exchange moves preserve the rows; payloads stay canonical; ordinary text classified
  by round without text heuristics; one compact summary line above the bubble with provisional
  text until classification, final text only in the bubble and message Copy, tool names with
  trusted metadata for counters/grouping, independently expandable entries, persistent ID-only
  expansion in browser storage `lily.chat.activityExpansion`, and legacy/unknown fallback; live
  voice reasoning/tool/activity over an out-of-band sink that bypasses the event spool; speech
  eligibility by first technical round streaming with a tool-boundary flush, confirmed final
  spoken once after successful completion, action-only success without extra speech, and Decision
  `currentReply` limited to speech-eligible text; replay and barge-in rules unchanged. The agreed
  deferred direction (external OpenCode tasks, result announcements) and the undecided questions
  (announcement timing, restart, ambiguous cancel, launch race, long local tools) remain open and
  unimplemented. Schema/move aspects were superseded by item 66 (ADR-0028): the fresh
  `000001_init.sql` schema replaces the incremental migration chain (including migration 6) and
  the activity model is retained without exchange moves. Full decisions, alternatives,
  consequences and verification goals:
  [ADR-0027](decisions/0027-reply-activity-and-provider-independent-tts.md).

## Accepted decision (item 66, implemented 2026-12-30)

- **66 — One Lily dialogue, turn history, shared text/voice stream and global usage.** Accepted
  and implemented (owner, 2026-12-30) per
  [ADR-0028](decisions/0028-one-lily-one-history.md). Effective behavior: one dialogue with no
  `ConversationID`, conversation aggregate/list/archive/create/rename/delete/auto-title or
  `create_conversation` tool and exchange move; the sidebar keeps its full shell only (Chat,
  Settings, Journal, reserved future area with no fictitious entries); a Turn is one accepted
  batch of user messages plus one assistant reply, begun atomically with validation/model build
  before writes, streamed with current-reply-only checkpoints, finalized atomically with
  `ReplyStats`, and recovered at startup as failed `"interrupted by restart"` keeping the batch;
  one active reply identified by `replyID`, stale/terminal cancels are no-ops, one terminal claim
  wins, and new sends are rejected/unavailable while a reply is active (no send queue in this
  step; a future queue for the single dialogue remains deferred without a timeline); UI history reads bounded `seq` keyset pages (opaque cursor,
  default 50, max 200) and a separate lightweight context reader preserves the ADR-0014 whole-unit
  budget without loading the whole history (history is not memory); tools remain model-invoked
  custom registry entries with no built-in tool; typed text and STT share one bootstrap turn
  coordinator/stream, TTS speaks both origins when `lilyVoiceEnabled` regardless of microphone
  and is fail-closed when disabled/unreadable, speech eligibility stays ADR-0027, and an accepted
  typed send after a terminal reply retires residual speech as an interruption before the new
  turn (rejected/stale sends do not, and explicit typed text does not call the decision model);
  usage is global all-time with bounded paged detail and retained per-message attribution in an
  append-only ledger with no conversation column/cascade/re-attribution; the schema is one
  SQL-only Goose `000001_init.sql` in a fresh `lily-dialogue.db`, with legacy `lily.db` untouched,
  explicit legacy env paths rejected, incompatible schemas failing closed and no data transfer.
  Memory, tasks, future task titles, integrations, a future single-dialogue message queue and
  other deferred topics are separate later decisions; the old per-conversation message queue
  (42/59) is obsolete and a future queue is deferred, while conversation titles/rename (51/56/62)
  are withdrawn. Verification: automated Go/race/lint, temporary SQLite, fake providers, frontend
  pure-module/build/lint and mock smoke are recorded in the owning documents; native desktop,
  real providers, audio hardware, a user database and P3/P6 echo hardware acceptance remain
  unverified. [conversation-contracts](architecture/conversation-contracts.md),
  [persistence](architecture/persistence.md), [statistics](architecture/statistics.md),
  [domain-model](architecture/domain-model.md), [design/chat](design/chat.md),
  [design/statistics](design/statistics.md), [design/voice](design/voice.md).

## Process decisions (owner-confirmed 2026-12-26)

- **FSD-lite for the frontend**: keep `app → features → components → components/ui` with
  `stores`/`lib` below; cross-feature composition is allowed through a feature's public `index.ts`;
  full FSD is not introduced. [frontend](standards/frontend.md).
- **Small behavioural fixes** are allowed as separate PRs (including alongside refactoring work).

## Dropped from scope

- **Server/headless mode** — dropped by the owner on 2026-12-24: not implemented and no longer
  planned. There is no `server` build tag; the build/CI contract is CGO-only (`CGO_ENABLED=1`;
  `!cgo` stubs compile for cross-platform unit tests only). The desktop app on Wails v3 is the only
  runtime mode. [ADR-0001 Wails v3](decisions/0001-wails-v3.md),
  [ADR-0005 cgo audio boundary](decisions/0005-cgo-audio-build.md).
- **Multiple conversations, archive, conversation create/delete/rename/select and exchange move**
  — dropped by item 66 (2026-12-30, [ADR-0028](decisions/0028-one-lily-one-history.md)): Lily has
  one dialogue; the old `lily.db` is left untouched and unavailable to the new schema.

## Left for the future (not blocking)

- **Vision (VLLM)**: screen and webcam capture; technology and dependencies open
  ([vision](features/vision.md)); not in the MVP.
- **Silent reply**: the arbiter gets a silent outcome; a prompt decides when no reply is needed
  ([silent-replies](features/silent-replies.md)); not implemented.
- **Name trigger ("Лили", "Лилия" and derivatives)**: always answer when called by name; no
  trigger-word feature exists yet ([name-trigger](features/name-trigger.md)); not implemented.
- **Wake-word** in voice mode: future microphone-open trigger
  ([audio-pipeline](architecture/audio-pipeline.md#wake-word-future-not-in-mvp)); echo cancellation
  is done (23, 64); `bargeIn` defaults on (64); P3/P6 remain pending before hardware acceptance.
- **Future app tools** beyond the remaining custom registry: none invented, no built-in tool
  ([ADR-0006 app tools](decisions/0006-app-tools.md)); a `Temp` audio spool stays optional
  (deletion, encryption, tests).
- **Linux desktop and macOS**: after the Windows version stabilizes.
- **Discord integration** (text + voice, DAVE): planned, not implemented; its assumed
  server/headless host was dropped 2026-12-24; libraries not in `go.mod` yet
  ([discord](integrations/discord.md)); `edit_stream` and voice control commands future too.
- **OpenCode** subagent/app tool with its own dialogue window: planned, not implemented (14); owns
  its project selection (Lily has no project/workspace model); HTTP API auth scheme, version
  matrix and permissions need live verification ([opencode](integrations/opencode.md)).
- **Channel bindings API**: future contract only; no `channel_bindings` table exists in the
  single-dialogue schema; integrations context and `ChannelBindingRepository` are planned
  ([persistence](architecture/persistence.md)).
- **Message queue for the single dialogue** (items 42/59): future/deferred without a timeline.
  Current behavior keeps rejecting/unavailable new sends while generation is active; the old
  per-conversation queue design is obsolete. Display, storage, ownership and architecture are
  undecided ([message-queue](features/message-queue.md)).
- **Message undo/redo** of user edits and rollbacks: future, not implemented
  ([message-undo-redo](features/message-undo-redo.md)); separate from the message actions (43:
  Copy implemented; Retry and Edit planned).
- **Memory, tasks, future task titles and integrations** are separate later decisions; no task,
  project or memory feature exists and the sidebar has no placeholder entries
  ([ADR-0028](decisions/0028-one-lily-one-history.md)).
- **Localization** (Russian i18n; English UI is current): future, feature doc only
  ([localization](features/localization.md)); implementation and architecture pending (47).
- **Small-model setting** for conversation auto-titles was withdrawn by item 66; a future
  auxiliary-model/task-title decision is separate (51, 62; [small-model](features/small-model.md)).
  Manual rename (56) is withdrawn with the conversation object.
- **Onboarding setup wizard** for a missing LLM profile: deferred future work (53); the existing
  "open Engine profiles" hint stays.
- **TTS voice picker** (MVP free-text `ttsVoice`; list when a provider exposes voices);
  **component tests** (Vitest planned; pure store modules have `node:test` in CI).

## Pending gates and unverified items

- **Voice hardware gates (P3/P6)**: P3/P6 owner-hardware verification of the combined progressive
  Sparse→Speex hybrid remains pending before hardware acceptance; `bargeIn` defaults on for fresh
  and legacy-missing settings and an explicit saved `false` is honored (items 55 and 64), no
  automatic microphone opening exists, and only owner evidence changes a gate. Sparse-only trials do
  not verify the combined hybrid. `EchoGateEnforce` stays rejected and the
  [ADR-0019 echo-dominance gate](decisions/0019-echo-dominance-gate.md) stays Shadow-only developer
  instrumentation (off by default, never mutes); under the hybrid its evidence is unsupported/zero
  and the gate stays off (Shadow off); valid mixed evidence remains open. No hardware acceptance
  exists ([design/voice](design/voice.md#limitations-and-pending-gates)). Unverified scope, required
  evidence and consequence of failure:
  [echo-cancellation](architecture/echo-cancellation.md#verification-and-pending-gates),
  [testing-voice](standards/testing-voice.md#hardware-measurement-gates).
- **Single-dialogue verification (item 66)**: automated Go build/test/race/lint, temporary-file
  SQLite, fake-provider and coordinator tests, 211 frontend pure-module tests, frontend
  build/lint and mock smoke (Lynae) passed on 2026-12-30; integration-tag bootstrap sources compile
  only. Native desktop, real providers, audio hardware and a user database were not verified; no
  manual single-dialogue UI/voice smoke run is recorded yet
  ([conversation-contracts](architecture/conversation-contracts.md#verification-and-pending-gates),
  [persistence](architecture/persistence.md#verification-and-pending-gates),
  [design/chat](design/chat.md#verification-and-pending-gates)).
- **External OpenCode authentication**: Bearer pairing token vs Basic `opencode:<password>`,
  behaviour on 401 — verify on a live server; self-launch confirmed by claudian
  ([opencode](integrations/opencode.md)).
- **Frontend component/Vitest tests** planned for every design surface (pure store modules have
  `node:test`; [testing](standards/testing.md)); the real-provider integration suite is manual only,
  never in CI ([testing-integration](standards/testing-integration.md)).
- **Open owner questions** (non-blocking):
  [vision](features/vision.md#mvp-status-and-open-questions),
  [name trigger](features/name-trigger.md#open-questions-owner),
  [silent replies](features/silent-replies.md#open-questions-owner),
  [message undo/redo](features/message-undo-redo.md#open-questions-owner),
  [localization](features/localization.md#open-questions-owner),
  [OpenCode server ownership](integrations/opencode.md#risks-and-revalidation-before-implementation).
  The UX and small-model questions were resolved (items 59–62); items 42/59 in their old
  per-conversation form are obsolete, with a future single-dialogue queue deferred; items
  51/56/62 (conversation auto-titles/rename) were withdrawn by item 66.
- **Reply activity and speech policy (item 65)**: Go build/tests/`-race`/lint (including SQLite
  `-race`), frontend build/typecheck/lint and tests, mock browser checks and fake voice Go
  end-to-end passed; SQLite migration/activity tests ran on temporary databases only, no live
  database was used. Real providers (distinct-channel, channel-less and multi-round tool callers),
  audio hardware and the native desktop shell remain unverified. Live UI after a terminal save
  failure may temporarily differ from a restored snapshot, and unknown future activity index
  versions are not losslessly preserved on rewrite
  ([conversation-contracts](architecture/conversation-contracts.md#verification-and-pending-gates),
  [audio-pipeline](architecture/audio-pipeline.md#verification-and-pending-gates),
  [design/chat](design/chat.md#verification-and-pending-gates),
  [ADR-0027](decisions/0027-reply-activity-and-provider-independent-tts.md)).
- **Other unverified facts**: none; the `omnivoice` PCM response is verified as chunked s16le 24 kHz
  mono streaming ([ADR-0011 streaming TTS](decisions/0011-streaming-tts.md)).
- **Resolved earlier**: Silero VAD ONNX inputs/outputs and pinned checksum (11,
  [ADR-0005 cgo audio boundary](decisions/0005-cgo-audio-build.md)); `omnivoice` request fields (6);
  `internal/audio` resampler covered by tonal/chunked tests (alias attenuation, latency,
  8000..384000 Hz — [audio-pipeline](architecture/audio-pipeline.md)).
