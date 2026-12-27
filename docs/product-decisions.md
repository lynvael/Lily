# Owner decisions

Status: Current (agreed 2026-12-23; items 20–36 approved through 2026-12-26; item 12 amended 2026-12-27 by ADR-0023)
Scope: owner-approved, excluded or deferred decisions by stable number (1–36; never reused).
Behavior and limits live in the linked architecture, standards and design documents; rationale in
the linked ADRs. Pending gates: [Pending gates](#pending-gates-and-unverified-items).

No blocking questions remain from 2026-12-23. Items 1–19 (except future items 1, 5, 9, 14) and
items 20–36 are implemented; item 12's 2026-12-27 amendment (ADR-0023) is implemented, and item
13's default flip plus the P3/P6 gate remain pending. The
[ADR-0019 echo-dominance gate](decisions/0019-echo-dominance-gate.md) is Shadow-only developer
instrumentation (off by default, never mutates frames, `EchoGateEnforce` rejected, P3/P6
pending); `bargeIn` defaults to `false` until P6.

## Accepted decisions (items 1–19)

- **1 — VLLM, the "eyes" of the main model.** Future (not built): screen and webcam vision for the
  text-only main LLM; a future `vision` context and engine profile; MVP unchanged.
  [vision](features/vision.md).
- **2 — Frontend: TypeScript + React, Zustand, shadcn/ui, Tailwind CSS.** Implemented; Wails
  bindings + events. [frontend](standards/frontend.md),
  [ADR-0001 Wails v3](decisions/0001-wails-v3.md).
- **3 — SQLite from the start (not in-memory); settings and profiles stay JSON files.** Implemented;
  `ChannelBindingRepository` planned; voice spool also SQLite (15).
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
  volume, hands-free barge-in (`bargeIn` default off = half-duplex; AEC 23; noise suppression 24),
  optional arbiter, streaming TTS, devices + mic meter (26), 300 ms auto-save.
  [voice](design/voice.md), [ADR-0011 streaming TTS](decisions/0011-streaming-tts.md).
- **11 — Voice pipeline MVP (cgo audio build).** Implemented: per-session VAD (ONNX Runtime); `!cgo`
  stubs for tests only (no `server` build tag). **Voice is ordinary chat**:
  `EnableMic(conversationID)`, `DisableMic()` never cancels reply/TTS/playback, standard `reply.*`
  events, empty STT transcript is no speech, new conversations only via `create_conversation` (12);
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
  [conversation-contracts](architecture/conversation-contracts.md),
  [ADR-0006 app tools](decisions/0006-app-tools.md).
- **13 — Barge-in + optional arbiter; originally headphones-first, now hands-free (AEC 23).**
  Implemented; `bargeIn` default `false` until P6; mic off never cancels reply/TTS/playback; empty
  STT transcript is `NoSpeechDetected`; no `arbiterProfileId` → immediate `yield`; outcomes
  superseded by 18. [barge-in](architecture/barge-in.md),
  [ADR-0007 barge-in arbiter](decisions/0007-barge-in-arbiter.md).
- **14 — OpenCode = future subagent/app tool with its own dialogue window; invoked by Lily's
  model.** Planned, not implemented: not an external turn driver; no harness of Lily's own;
  `BeginExternalTurn`/`ExternalTurn` removed; claudian is an API reference only (9).
  [opencode](integrations/opencode.md), [ADR-0006 app tools](decisions/0006-app-tools.md).
- **15 — Final-audit decisions.** Implemented: narrow `voice ↔ conversation` port; negotiated
  playback; voice spool 256 + 768 SQLite (1024); startup recovery; non-blocking
  `ReplyStream.Close()`; single `ToolRegistry`; `DefaultModelPatch`; mock excluded from production;
  ESLint 10 flat config; `onnxruntime.dll` shipped.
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
  `continue` queues and batches pending phrases at natural reply end; `retort` adds a transient
  system-prompt directive (never stored). [barge-in](architecture/barge-in.md),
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
  default `false` until P6; item 24 adds the only user DSP controls; AEC runs whenever the mic is
  enabled, independent of `bargeIn`/state.
  [ADR-0019 echo-dominance gate](decisions/0019-echo-dominance-gate.md) is Shadow-only developer
  instrumentation (off by default, never mutes, `EchoGateEnforce` rejected, P3/P6 pending).
  [echo-cancellation](architecture/echo-cancellation.md),
  [ADR-0013 echo cancellation](decisions/0013-echo-cancellation.md).
- **24 — Noise suppression toggle + dB level (only user DSP controls).** Implemented:
  `noiseSuppression` (default `true`), `noiseSuppressionDb` (0..40 dB, default 15, step 1; out of
  range → `ErrInvalidNoiseSuppressionDb`); no tuning knobs; off bypasses preprocessor suppression
  while linear AEC keeps running; legacy files load `true`/15.
  [echo-cancellation](architecture/echo-cancellation.md),
  [ADR-0013 echo cancellation](decisions/0013-echo-cancellation.md).
- **25 — LLM context-window budget for chat history.** Implemented: `openai` LLM profile optional
  `context_window` (default 16384 as form prefill only; absent/unset = **no trimming**).
  `conversation/app` trims stored history by whole units (newest → oldest; newest must fit), never
  the transient tool-call tail, fails `ErrContextBudgetExhausted` when it does not fit; Settings
  blocks `maxTokens` above a quarter of the window.
  [conversation-contracts](architecture/conversation-contracts.md),
  [ADR-0014 LLM context budget](decisions/0014-llm-context-budget.md).
- **26 — Audio devices, mic level monitor, output volume.** Implemented: device IDs are opaque
  strings (empty = default, ≤ 256 runes, `ErrInvalidAudioDevice`); capture failure user-visible (no
  silent fallback); playback failure retries once with default; input applies next `EnableMic`,
  output next voice reply, volume immediate; monitor `voice.micLevel` ~10 Hz, ephemeral.
  [audio-pipeline](architecture/audio-pipeline.md),
  [ADR-0015 audio devices and mic monitor](decisions/0015-audio-devices-and-mic-monitor.md).
- **27 — Settings UX/IA refresh.** Implemented: wider column (896 px), tabs Model/Audio/Voice/Engine
  profiles, advanced arbiter prompts collapsed, sticky save footer; no new npm dependencies; Engine
  profiles stays mounted so drafts and secrets survive; 300 ms auto-save unchanged.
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
  message text, no audio, local DB). [statistics](architecture/statistics.md),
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

## Left for the future (not blocking)

- **Vision (VLLM)**: screen and webcam capture; technology and dependencies open
  ([vision](features/vision.md)); not in the MVP.
- **Silent reply**: the arbiter gets a silent outcome; a prompt decides when no reply is needed
  ([silent-replies](features/silent-replies.md)); not implemented.
- **Name trigger ("Лили", "Лилия" and derivatives)**: always answer when called by name; no
  trigger-word feature exists yet ([name-trigger](features/name-trigger.md)); not implemented.
- **Wake-word** in voice mode: future microphone-open trigger
  ([audio-pipeline](architecture/audio-pipeline.md#wake-word-future-not-in-mvp)); echo cancellation
  is done (23); P6 remains the gate before the `bargeIn` default flips.
- **Future app tools** beyond `create_conversation`: registry fixed, none invented
  ([ADR-0006 app tools](decisions/0006-app-tools.md)); a `Temp` audio spool stays optional
  (deletion, encryption, tests).
- **Linux desktop and macOS**: after the Windows version stabilizes.
- **Discord integration** (text + voice, DAVE): planned, not implemented; its assumed
  server/headless host was dropped 2026-12-24; libraries not in `go.mod` yet
  ([discord](integrations/discord.md)); `edit_stream` and voice control commands future too.
- **OpenCode** subagent/app tool with its own dialogue window: planned, not implemented (14); HTTP
  API auth scheme, version matrix and permissions need live verification
  ([opencode](integrations/opencode.md)).
- **Channel bindings API**: `channel_bindings` table exists in migration 1; integrations context and
  `ChannelBindingRepository` planned ([persistence](architecture/persistence.md)).
- **Frontend i18n** (Russian later); **TTS voice picker** (MVP free-text `ttsVoice`; list when a
  provider exposes voices); **component tests** (Vitest planned; pure store modules have `node:test`
  in CI).

## Pending gates and unverified items

- **Voice hardware gates (P3/P6)**: `bargeIn` stays default `false`, `EchoGateEnforce` stays
  rejected and the [ADR-0019 echo-dominance gate](decisions/0019-echo-dominance-gate.md) stays
  Shadow-only developer instrumentation (off by default, never mutes) until the manual P6 hardware
  smoke pass; P3/P6 owner-hardware measurement is pending and only owner evidence changes a gate.
  Unverified scope, evidence and failure consequence:
  [echo-cancellation](architecture/echo-cancellation.md#verification-and-pending-gates),
  [testing-voice](standards/testing-voice.md#hardware-measurement-gates).
- **External OpenCode authentication**: Bearer pairing token vs Basic `opencode:<password>`,
  behaviour on 401 — verify on a live server; self-launch confirmed by claudian
  ([opencode](integrations/opencode.md)).
- **Frontend component/Vitest tests** planned for every design surface (pure store modules have
  `node:test`; [testing](standards/testing.md)); the real-provider integration suite is manual only,
  never in CI ([testing-integration](standards/testing-integration.md)).
- **Open owner questions** (non-blocking): [UX](design/ui-ux.md#open-questions-for-the-owner),
  [vision](features/vision.md#mvp-status-and-open-questions),
  [name trigger](features/name-trigger.md#open-questions-owner),
  [silent replies](features/silent-replies.md#open-questions-owner),
  [OpenCode server ownership](integrations/opencode.md#risks-and-revalidation-before-implementation).
- **Other unverified facts**: none; the `omnivoice` PCM response is verified as chunked s16le 24 kHz
  mono streaming ([ADR-0011 streaming TTS](decisions/0011-streaming-tts.md)).
- **Resolved earlier**: Silero VAD ONNX inputs/outputs and pinned checksum (11,
  [ADR-0005 cgo audio boundary](decisions/0005-cgo-audio-build.md)); `omnivoice` request fields (6);
  `internal/audio` resampler covered by tonal/chunked tests (alias attenuation, latency,
  8000..384000 Hz — [audio-pipeline](architecture/audio-pipeline.md)).
