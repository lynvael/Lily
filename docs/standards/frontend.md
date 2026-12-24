# Frontend

Status: up to date (agreed 2026-12-23; updated 2026-12-24 for streaming TTS notes, capabilities/keyring DTOs, profile form robustness, removed legacy interruption fields, user-facing noise suppression toggle/dB level controls, the tabbed Settings screen, LLM context-window row/validation, audio device selects + microphone level meter + output volume, and sound tags hidden in the chat display only)
Date: 2026-12-24

Owner decision: **TypeScript + React**; state — **Zustand**, components — **shadcn/ui**,
styles — **Tailwind CSS**. The frontend is presentation and local UI state; business logic, data
and secrets live in Go. The contract with the backend: generated Wails bindings + events; the physical
structure and build entry points — [project-structure.md](../architecture/project-structure.md).

Versions checked 2026-12-23: npm packages — via `https://registry.npmjs.org/<pkg>/latest`,
the Wails template — from the sources of tag `v3.1.0` (<https://github.com/wailsapp/wails/tree/v3.1.0>);
actual installed ranges — `frontend/package.json` and `frontend/package-lock.json`.

## Stack and versions

| Package | Version (in `frontend/package.json`) | Note |
|---|---|---|
| Node.js | 26 (installed) | covers the engines of all packages below |
| npm | bundled with Node | package manager: the default, no extra setup, `PACKAGE_MANAGER` in the Wails Taskfile is already `npm`; we do not bring in bun/pnpm without a need; `package-lock.json` is committed |
| React / react-dom | `^19.3.1` | shadcn/ui and Zustand 5 support React 19; types — `@types/react ^19.3.4`, `@types/react-dom ^19.3.0` |
| TypeScript | `~5.9.3` | template major 5.x (latest registry is 7.x native compiler); moving to 7.x — after checking toolchain compatibility |
| Vite, @vitejs/plugin-react | `^8.4.5`, `^6.4.0` | |
| Tailwind CSS, @tailwindcss/vite | `^4.3.5`, `^4.3.5` | v4: CSS-first (`@import "tailwindcss"`, `@theme`), `tailwind.config.*` not needed; a Vite plugin instead of the PostCSS chain |
| shadcn (CLI) | 4.24.1 (latest) | `npx shadcn@latest init` / `add`; components are copied into `src/components/ui` and committed; compatible with Tailwind v4 |
| Zustand | `^5.1.1` | per-feature stores, without provider wrappers |
| cn | `^0.5.2` | className merge helper; re-exported from `src/lib/utils.ts` (`export { cn } from "cn"`) so shadcn/ui components generated with the `@/lib/utils` alias keep working |
| @wailsio/runtime | `3.1.0` | pinned by the generator in lockstep with the Wails CLI (v3.1.0 — [libraries.md](libraries.md)) |
| ESLint | `^10.17.0` | flat config (`eslint.config.js`): `@eslint/js ^10.0.1`, `typescript-eslint ^8.77.0`, `eslint-plugin-react-hooks ^7.1.1`, `eslint-plugin-react-refresh ^0.5.8`, `globals ^17.15.1`; ignores `dist`, `node_modules`, `bindings`; scripts `lint` (`eslint .`) and `lint:fix` |
| Vitest | **planned** (not installed) | no `vitest` in `package.json`/lock and no frontend test files; pure store/util logic only when added |

## Wails v3: template and build

- Scaffold — `wails3 init -t react`: in v3.1.0 the TypeScript template is called `react`
  ("React + Vite (TypeScript)"); `react-ts` is accepted as a legacy suffix, the JS variant — `react-js`.
- The template creates `frontend/` (`index.html`, `src/`, `vite.config.ts`, `tsconfig.json`) and a Taskfile
  in the root; `vite.config.ts` wires the `wails("./bindings")` plugin from `@wailsio/runtime/plugins/vite`.
- `wails3 dev` / `wails3 build` build the frontend and generate bindings into
  `frontend/bindings/github.com/lynvael/Lily/internal/ui/...`: JS modules with JSDoc
  (`chatservice.js`, `settingsservice.js`, `profilesservice.js`, `voiceservice.js`, `models.js`,
  `events/index.js`). We do not edit or commit generated code (`.gitignore`); in CI/builds it is
  generated in place.
- `frontend/dist` (the `vite build` output) is embedded into the binary via `embed.FS` in the root
  `assets.go` (`package lily`, `//go:embed all:frontend/dist`); server/headless mode is out of scope
  (dropped 2026-12-24). `frontend/dist/.gitkeep` is a placeholder for embed on a clean clone: `.gitignore`
  ignores `frontend/dist/*` except `.gitkeep`; Vite recreates `dist` on build.
- Production frontend build: `tsc && vite build --mode production` (template scripts); the dev port
  is set by Wails (`WAILS_VITE_PORT`, default 9245, `strictPort`).
- The mock backend is a lazy dynamic-import chunk and is absent from the production build; see
  "Backend selection" below.

## `frontend/` structure

```
frontend/
├── src/
│   ├── app/                  # entry point, screen composition/routing
│   ├── components/
│   │   ├── ui/               # shadcn/ui primitives (copied by CLI, committed)
│   │   └── common/           # shared presentational components
│   ├── features/
│   │   ├── chat/             # chat: messages (soundTags.ts hides known TTS tags in assistant bubbles), input, cancelling generation
│   │   ├── voice/            # voice: microphone button, state indicator
│   │   ├── settings/         # model profile + context-window row, sampling, prompt, AudioSettingsSection (devices, mic meter, output volume), voice controls (barge-in, noise suppression toggle + dB slider, arbiter prompts Collapsible) in a tabbed SettingsScreen
│   │   └── integrations/     # planned: Discord connection/bindings/status (OpenCode is a separate future window)
│   ├── stores/               # Zustand: chatStore, voiceStore, settingsStore, integrationStore
│   ├── lib/
│   │   └── wails/            # typed wrappers over bindings and events
│   ├── hooks/                # shared hooks (event subscriptions, etc.)
│   └── styles/               # Tailwind entry point (globals.css), theme tokens
├── bindings/                 # generated by wails3; do not edit, do not commit
├── dist/                     # Vite build; embedded into the binary
├── eslint.config.js          # ESLint 10 flat config
├── index.html
├── package.json / package-lock.json
├── vite.config.ts
└── tsconfig.json
```

In practice, the implemented frontend contains `features/chat` (incl. `MessageBubble.tsx`,
`soundTags.ts`), `features/settings` (incl. `SettingsScreen.tsx`, `AudioSettingsSection.tsx`,
`EngineProfilesCard.tsx`, `ProfileForm.tsx`, `profileParams.ts`, `profileSecrets.ts`, `sampling.ts`),
`features/voice`, `stores/chatStore|settingsStore|profilesStore|voiceStore|uiStore`,
`lib/backend.ts|wailsBackend.ts|mockBackend.ts`; `components/ui` holds the shadcn primitives
including `tabs.tsx` and `collapsible.tsx` (Radix). `features/integrations`,
`stores/integrationStore` and a separate `lib/wails/`/`hooks/` layer are planned (the current code
keeps backend wrappers in `lib/` and event subscriptions in feature hooks such as
`features/chat/useReplyEvents.ts` and `features/voice/useVoiceEvents.ts`).

Rules:

- Import direction: `app` → `features` → `components` → `components/ui`; `stores` and `lib`
  do not depend on `features`/`components`.
- Bindings are generated as JS modules with JSDoc and are not committed, so TS DTO types are currently
  mirrored manually in `src/lib/backend.ts` (checked against `internal/ui/dto.go`), and service modules
  are connected dynamically via `import.meta.glob` in `src/lib/wailsBackend.ts` using the masks
  `../../bindings/**/chatservice.js`, `../../bindings/**/settingsservice.js`,
  `../../bindings/**/profilesservice.js` and `../../bindings/**/voiceservice.js` (voice module
  optional) — without generated bindings the project still compiles. Events are subscribed via
  `Events.On` from `@wailsio/runtime`.
- **Backend selection** — `initBackend(): Promise<Backend>` (memoized) and `getBackend()` in
  `src/lib/backend.ts`; `main.tsx` awaits `initBackend()` before rendering and on failure renders the
  `Lily cannot start` screen with the error text. Rules: `VITE_BACKEND=wails` without bindings → an
  error with the hint `wails3 generate bindings`; `VITE_BACKEND !== "mock"` with generated bindings →
  the Wails backend; `import.meta.env.DEV` or `VITE_BACKEND === "mock"` → the in-memory mock imported
  dynamically (`await import("./mockBackend")`, a separate lazy chunk; not present in the production
  bundle); production without bindings and without `VITE_BACKEND=mock` → an error with the same
  `wails3 generate bindings` hint (no silent mock). `getBackend()` throws if called before
  initialization. The mock (`mockBackend.ts`, browser development without Go) has canned replies and
  demo triggers `/fail`, `/slow`, `/new`, `/tags` (a reply with TTS sound tags, including a split
  tag), an in-memory profile catalog with engine descriptors/schemas and
  full capabilities (incl. `context_window` on the LLM profile and the `omnivoice` sound tags),
  derived secret refs with collision checks, a snapshot `keyringAvailable` flag,
  secret statuses (a `keyringSecrets` set), decision profiles and arbiter prompts, fake audio
  devices (`inputs`/`outputs`), validated `selectAudioInputDevice`/`selectAudioOutputDevice` and a
  simulated ~100 ms mic level monitor (start/stop, device existence check); it does not persist
  data and is never used in a production bundle.
- A store is a slice of feature state (selectors, no business rules); settings are persisted only
  through Go (`SettingsService`), not in localStorage. Settings edits are auto-saved after a 300 ms
  debounce (`SETTINGS_SAVE_DEBOUNCE_MS` in `settingsStore.ts`): there is no Save button; pending
  edits flush on leaving the settings screen/`beforeunload`; saves are serialized (one batch at a
  time, latest value wins), a failed batch is retried together with the next edit or by "Retry",
  and invalid values are not sent (`Fix invalid fields to save`); Saving…/Saved statuses remain;
  backend methods stay immediate.
- `components/ui` — shadcn primitives only; custom components go in `components/common`
  or inside a feature.

## Contract with Go

Bound services in `internal/ui` (a thin presentation adapter — [project-structure.md](../architecture/project-structure.md)):

**Implemented:**

| Service | UI scenarios |
|---|---|
| `ChatService` | sending a message, streamed reply, cancelling generation, conversation history; events `reply.*` and `conversation.created` (app tools) |
| `SettingsService` | default LLM model profile (system prompt, sampling), STT/TTS/arbiter profile selects (`sttProfile`/`ttsProfile`/`arbiterProfileId`), arbiter prompts (custom + read-only built-in previews), audio input/output device IDs (`audioInputDevice`/`audioOutputDevice`, empty = system default), playback volume, TTS voice, voice barge-in toggle, noise suppression toggle + 0–40 dB level slider; auto-save debounce (no Save button) |
| `ProfilesService` | engine profile catalog (LLM/STT/TTS/decision) CRUD, schema-driven parameter forms, read-only derived key name (`LILY_<TYPE>_<ID>`), write-only secret status/set/clear per profile, engine capabilities DTO (incl. sound tags) and snapshot keyring availability; profile deletion clears the derived keyring entry |
| `VoiceService` | microphone on/off (transcription-only semantics), voice session state, barge-in decisions, volume, audio device listing (`GetAudioDevices`), microphone level monitor (`StartMicMonitor`/`StopMicMonitor`, ephemeral `voice.micLevel`) |

**Planned (not implemented):**

| Service | UI scenarios |
|---|---|
| `IntegrationService` | Discord connection, channel bindings, status; OpenCode is a future separate dialogue window/app tool (not an in-chat integration screen) |
| Streaming STT, wake-word, voice picker | separate future interfaces/screens — see "Future" |

Not implemented in the frontend: i18n (UI copy is English), Discord UI (`features/integrations`), the future OpenCode separate window, streaming STT partial results, Vitest tests. `features/voice`, `stores/voiceStore`, `VoiceService` bindings, the tabbed settings screen (Model with the context-window row and validation, Audio with device selects/mic meter/output volume, Voice with the speech/interaction cards and the collapsed advanced prompts, Engine profiles), the profiles/secrets UI, sound-tag hiding in `features/chat` and the startup error screen are implemented. Streaming TTS is a backend capability (`StreamingSynthesizer`, [ADR-0011](../decisions/0011-streaming-tts.md)) and needs no separate UI control; linear echo cancellation is always on with the microphone (SpeexDSP, [ADR-0013](../decisions/0013-echo-cancellation.md)) and has no off switch, while its preprocessor noise suppression is user-configurable via the two voice settings controls.

- Methods take primitives/DTOs and return DTOs/errors; domain types are not exposed outward
  (contracts — [ports.md](../architecture/ports.md)).
- Streamed replies — via Wails events `reply.delta`, `reply.done`, `reply.failed`,
  `reply.cancelled` for text and voice turns. Payload fields — camelCase from the JSON tags of
  `internal/ui/dto.go`: `conversationId`, `messageId`, plus `delta` / `text` / `error`;
  `SendMessage(conversationID, text)` immediately returns the `messageId` of the assistant
  message, and further chunks and the terminal state come as events. `conversation.created
  {conversationId, title}` comes from the `create_conversation` app tool: the UI refreshes the
  conversation list and selects the new conversation (`chatStore.handleConversationCreated`:
  `loadConversations()` → `selectConversation()`); for text and voice (`voice/app` also switches
  its session target and emits `voice.state` with the new `conversationId`). Voice events:
  `voice.state {state, sessionId, conversationId, micEnabled, error?}`, `voice.transcript
  {conversationId, text}`, `voice.interruption {sessionId, conversationId, decision, transcript}`,
  `voice.micLevel {level, error?}` (ephemeral microphone level sample: normalized `[0,1]`,
  `error` omitted when empty; never spooled — camelCase; legacy `emotion`/`style`/`retort` fields
  were removed from the Go event and DTO, and `internal/voice/app/event_contract_test.go` pins the
  event kinds and payload fields against `internal/ui/dto.go`). In the UI — the
  `src/lib/wailsBackend.ts` wrapper and
  `Events.On` from `@wailsio/runtime` with unsubscribe in `useEffect`; `useReplyEvents` and
  `useVoiceEvents` (which also subscribes `voice.micLevel` → `voiceStore.applyMicLevel`) are
  called once at `App` level. `voice.transcript` adds an optimistic user
  message to the active conversation (`chatStore.applyVoiceTranscript`, `temp_voice_` id, dedupe)
  and reconciles it when the voice-turn `reply.*` terminal event arrives; while the mic is on the
  voice target follows the active conversation (`App.tsx` calls `EnableMic`/`DisableMic` on a
  conversation switch).
- `VoiceService` (thin wrapper over `voice/app.Service`): `EnableMic(conversationID)`
  (the UI passes the ID of the currently open conversation, which must exist — new conversations
  come from the `create_conversation` app tool or the "New conversation" button, not implicitly
  from the first speech segment; empty/unknown ID → error), `DisableMic()`, `GetVoiceStatus()
  VoiceStatus` (`state`, `available`, `micEnabled`, `volume`), `SetVolume(v float64)` (0..1),
  `GetAudioDevices() (AudioDevices, error)` (`{available, inputs, outputs}` with
  `AudioDevice {id, name, isDefault}` items; when voice is unavailable returns `available=false`
  with empty, non-nil lists and no error), `StartMicMonitor(deviceID string)` (empty = system
  default; `voice/app.ErrMonitorSuperseded` is treated as success; other errors are wrapped as
  `ui: start mic monitor: %w`) and `StopMicMonitor()` (idempotent; wrapped as
  `ui: stop mic monitor: %w`). In an unsupported `!cgo` compilation (builds are CGO-only)
  `StartMicMonitor` returns `ErrUnavailable` and `StopMicMonitor` succeeds.
  `wailsBackend` maps missing voice bindings to `{available: false, inputs: [], outputs: []}` for
  devices and no-ops for monitor start/stop; device fields are normalized (`id`/`name`/`isDefault`
  defaults).
  Mic semantics: `EnableMic` opens capture and makes speech transcription/sending active
  (including during `speaking` for barge-in when the `bargeIn` setting is on); `DisableMic` is
  **microphone off only** — it stops capture/transcription/sending speech and clears pending
  utterances, and never cancels Lily's current LLM reply, TTS or playback and never ends the
  session (state continues to `idle` when the reply finishes). `Stop` is not bound to the mic
  button. Voice turns are ordinary messages in that conversation: the UI stays on the chat
  screen and consumes `reply.*` events as for text. In an unsupported `!cgo` compilation (builds are CGO-only)
  `available=false` and `EnableMic` returns an error (controls hidden/disabled from the status, not from a build
  flag). `state` includes `arbitrating` while the optional arbiter is deciding a barge-in.
  `EnableMic` while already enabled: same `conversationID` → idempotent no-op; different
  `conversationID` → switches the session target (the in-flight reply stays in the origin
  conversation and is not cancelled, an in-flight capture/STT/arbiter attempt is not cancelled,
  the pending queue is cleared, VAD/segmenter are reset, `voice.state` is emitted with the new
  `conversationId`); `DisableMic` while already disabled is a no-op. A concurrent enable
  superseded by a newer `EnableMic` returns `voice/app.ErrEnableSuperseded`, which `VoiceService`
  treats as success (no UI error); other errors are wrapped as `ui: enable mic: %w`.
- `SettingsService`: `GetSettings()` returns `defaultModel { llmProfileId, systemPrompt, params }`,
  `sttProfile`, `ttsProfile`, `arbiterProfileId`, `arbiterSystemPrompt`, `arbiterDefaultPrompt`
  (read-only built-in), `arbiterRetortPrompt`, `arbiterRetortDefaultPrompt` (read-only built-in),
  `playbackVolume` (0..1), `ttsVoice` (free text), `bargeIn` (bool, default false),
  `noiseSuppression` (bool, default true), `noiseSuppressionDb` (integer 0..40 dB, default 15),
  `audioInputDevice` and `audioOutputDevice` (opaque device IDs, `""` = system default).
  `wailsBackend.normalizeSettings` fills missing `noiseSuppression`/`noiseSuppressionDb` from
  older generated bindings with `true`/15 and missing `audioInputDevice`/`audioOutputDevice` with
  `""`. There are no
  profile lists in the DTO anymore: profile options and schemas come from
  `ProfilesService.GetProfiles()`. `UpdateDefaultModel(args)` returns `void` (`Promise<void>`) —
  `SettingsService` only maps the DTO to `settings/app.DefaultModelPatch`; the domain merge lives in
  `settings/app.UpdateDefaultModelPatch` (starts from `DefaultGenerationParams()`, nil/omitted
  fields → backend default, explicit `0` preserved, `Stop: []` overrides the default), so the UI
  re-reads `GetSettings()` after saving because the backend normalizes/merges `params`; an empty
  `sttProfile`/`ttsProfile`/`arbiterProfileId` means "not selected" (arbiter empty = immediate
  yield); there are also `SelectSTTProfile(id)`, `SelectTTSProfile(id)`,
  `SelectArbiterProfile(id)` (decision profiles only), `UpdateArbiterSystemPrompt(prompt)`,
  `UpdateArbiterRetortPrompt(prompt)` (trimmed, ≤8000 runes, empty = built-in), `UpdatePlaybackVolume(v)`,
  `UpdateTTSVoice(voice)`, `UpdateBargeIn(enabled)`, `UpdateNoiseSuppression(enabled)`,
  `UpdateNoiseSuppressionDb(db)`, `SelectAudioInputDevice(id)`, `SelectAudioOutputDevice(id)` —
  all return `void` (`Promise<void>`). Backend
  methods are immediate (no server-side debounce). The frontend debounces **all** settings changes
  by 300 ms after the last edit (no Save button; Saving…/Saved statuses and a Retry button on error
  remain; invalid values are not saved and show an error under the field/footer; leaving Settings
  or `beforeunload` flushes pending edits). The Settings screen is tabbed — Model / Audio / Voice /
  Engine profiles — with a sticky footer status on every tab and a `max-w-4xl` column; the Engine
  profiles tab stays mounted (`forceMount`, `hidden`) so profile form drafts survive tab switches;
  Model and Voice tab triggers show an error dot while invalid (`TabErrorDot`, sr-only "(has
  validation errors)"). Model tab: LLM profile select (empty hint "No profiles configured — "
  + link "open Engine profiles"), a read-only "Context window" row built from the selected LLM
  profile's `params.context_window` (`N tokens` or "Not set — conversation history is not trimmed",
  with an "Open Engine profiles" link), system prompt, generation params in a 2-column grid.
  `validateParamsDraft(draft, contextWindow)` adds the rule `maxTokens <= floor(contextWindow/4)`
  using `DEFAULT_MAX_TOKENS = 2048` when the Max tokens field is empty; the message is
  `At most N (a quarter of the W-token context window)` and blocks saving. Voice tab: Speech card
  (STT/TTS selects with "None (not selected)" and empty-profile link hints, free-text TTS voice)
  and Interaction card (barge-in, noise suppression + dB slider, decision model select,
  `Collapsible` "Decision and retort prompts (advanced)" — collapsed by default with both built-in
  prompts read-only, custom textareas and Reset to default). Audio tab:
  `AudioSettingsSection` (see "Voice UX" below).
  Playback volume (Audio tab) applies to playback immediately via
  `VoiceService.SetVolume` while `playbackVolume` is persisted through the debounced settings
  update. `ttsVoice` is a free-text field (empty = engine/profile default; max 100 characters);
  there is no voice list from the provider in the MVP — a picker replaces it when a provider
  exposes a voice endpoint. `bargeIn` is a "Voice barge-in (hands-free)" toggle (default off
  until the manual hardware smoke gate; off = half-duplex fallback): hint "Lets you interrupt Lily
  while she is speaking — works with speakers or headphones. Lily cancels her own voice from the
  microphone; turn off for half-duplex if she still interrupts herself. A headset's hardware mute
  switch isn't visible to Lily, so barge-in cannot work while muted.". Linear echo cancellation is
  always on with the microphone ([ADR-0013](../decisions/0013-echo-cancellation.md)) and has no
  switch. The voice card also exposes the only user DSP controls: a `Switch` "Noise suppression"
  (`noiseSuppression`, default on) with hint "Suppresses background noise and Lily's residual echo
  from the microphone." and a `Slider` "Noise suppression level" (`noiseSuppressionDb`, min 0, max
  40, step 1, showing `<db> dB`, default 15, disabled when the toggle is off) with hint "Maximum
  attenuation 0–40 dB; higher values suppress more but may make interrupting harder.". Turning it
  off leaves linear AEC running (only preprocessor suppression is bypassed; Speex estimates the
  noise floor adaptively, so there is no separate Auto control); `db=15` preserves the tuned
  15/40/15 behavior; changes are auto-saved with the same 300 ms debounce and applied live on the
  backend's next ~100 ms poll. The mock applies both fields and rejects `noiseSuppressionDb` that
  is not a finite integer in 0..40 ("Noise suppression level must be an integer between 0 and 40
  dB"). When `bargeIn` is off, frames during `speaking` are dropped; when on, barge-in can interrupt Lily
  (optionally via the decision-model arbiter selected in Settings — only `decision` profiles are
  listed; helper text explains empty = yield immediately).
  The two arbiter prompts show the built-in text read-only (`<pre>`), a custom textarea and a
  "Reset to default" button; helper texts explain that the outcome keys stay fixed and that the
  retort prompt is transient and used only for retort replies.
- `ProfilesService` (`profilesservice.js`): `GetProfiles()` returns `{profiles, engines,
  keyringAvailable}` — `EngineProfile { id, type, engine, endpoint, model, secretRef, hasSecret,
  secretSource, keyringStored, keyringAvailable, params }` and engine descriptors `{ id, type,
  displayName, description, capabilities, params: ParamSpec[] }` of all four kinds
  (LLM/STT/TTS/decision); `secretRef` is **read-only and derived** from `type`/`id`
  (`LILY_<TYPE>_<ID>`; the profile DTO exposes it, profiles store no `secret_ref`).
  `EngineDescriptor.capabilities` is `EngineCapabilities { streaming, languages, voices,
  sampleRates, formats, soundTags, maxContextTokens }`; Go always emits slice fields as JSON arrays
  (`[]`, never `null`) and `wailsBackend.ts` normalizes missing/legacy capabilities (`normalizeCapabilities`)
  so older bindings still load; `soundTags` are surfaced to the UI through this DTO.
  `ProfilesSnapshot.keyringAvailable` is the snapshot-level keyring probe (independent of profiles,
  so it is meaningful on a fresh install with zero profiles); a failed per-profile secret status in
  Go degrades that profile to source `none`/no flags instead of failing the snapshot.
  `CreateProfile`/`UpdateProfile(input: ProfileInput)` take
  `{ id, type, engine, endpoint, model, params }` — **no secret reference field** — and return the
  saved profile with fresh derived secret status; `DeleteProfile(kind, id)` surfaces the backend
  "profile in use" error and, on success, the backend best-effort deletes the profile's derived
  keyring credential; `SetSecret(ref, value)` and `ClearSecret(ref)` remain ref-based (the ref
  is the derived key name) and return `SecretStatus { ref, hasSecret, source, keyringStored,
  keyringAvailable }`. Secret values are write-only and never returned. Settings → "Engine profiles"
  tab groups profiles by type (inline create/edit/delete with a confirm step), renders a
  schema-driven `ProfileForm` (`profileParams.ts`: string/number/integer/boolean/enum controls,
  defaults from the schema, client validation for required/number/integer/min/max/enum — no
  `step` check, `step` only sets the number input attribute; params built as JSON); booleans use a `Switch` defaulting to `false` (no unset/tri-state) and `buildProfileParams`
  always emits an explicit `true`/`false`; an optional enum's empty option is labeled `Default
  (<value>)` when the schema has a default and `Not set` otherwise. For the `openai` LLM engine
  the schema carries `context_window` (integer, default `16384`): `ProfileForm` prefills it only
  for a new profile (`defaultsDraft`); an existing profile whose params lack the key shows the
  numeric field empty (`draftFromProfileParams`/`absentDraftValue`), and `buildProfileParams`
  omits an empty number/integer field from saved params, so clearing the field saves a profile
  without `context_window` — "no trimming", matching the field help (see `internal/ui` and
  [ADR-0014](../decisions/0014-llm-context-budget.md)).
  The form computes the derived
  key name read-only as type and id are entered and shows the key section in create mode too
  (`deriveSecretRef(type, id)`; no Secret reference input), and when the selected engine has no
  registered descriptor in the snapshot it keeps the existing params, shows an inline error and
  disables Save (`descriptorUnavailable`). A per-profile key section (`profileSecrets.ts`)
  provides source label (`From environment`, `From .env`, `Stored in keyring`, `Not set`),
  Set/Replace/Clear for the derived ref, warnings when env/`.env` overrides the keyring and when
  the keyring is unavailable (`resolveSecretStatus` treats the snapshot-level `keyringAvailable`
  as authoritative and falls back to aggregating profile flags for older bindings), plus an inline
  confirm for deletion. `profilesStore` keeps the snapshot, caches secret statuses and reloads
  after mutations; list rows show a `Key: env|.env|keyring|none` badge with a
  `Key <ref>: <source label> (stored in keyring)` tooltip when the key is in the keyring.
  `EngineProfilesCard` stays mounted while another tab is active (`forceMount`, `hidden`) so
  profile drafts and secret inputs survive tab switches.
- Cancellation — a bound method call (`CancelGeneration`), not a local emulation; the UI reflects the
  terminal event, not its own assumption. `DisableMic` is not cancellation (the reply/playback
  continues); the voice session has no user-facing Stop.
- In an unsupported `!cgo` compilation (builds are CGO-only) voice is unavailable (no audio adapters registered in the stub): voice controls are hidden or
  disabled based on the backend status (`available=false`), not on a frontend build flag.

## Voice UX (implemented)

The reference is OpenAI's voice mode: one microphone button + an honest state indicator. The mic
button controls capture/transcription only; barge-in is in scope (hands-free with always-on linear echo
cancellation, `bargeIn` setting; the half-duplex fallback is `bargeIn=false`, default until the
manual hardware smoke gate; the noise suppression toggle/0–40 dB ceiling in Settings adjusts the
AEC preprocessor). Implemented in `features/voice` (`MicButton`, `VoiceIndicator`,
`useVoiceEvents`) and `stores/voiceStore`; details — [audio-pipeline.md](../architecture/audio-pipeline.md),
[ADR-0007](../decisions/0007-barge-in-arbiter.md), [ADR-0013](../decisions/0013-echo-cancellation.md):

- The "microphone on/off" button (`MicButton` in the composer, `aria-pressed`, labels "Turn
  microphone on"/"Turn microphone off") is the only activation point: `VoiceService.EnableMic(conversationID)`
  passes the ID of the currently open conversation (new conversations are created by the
  `create_conversation` app tool or the UI "New conversation" action). VAD segmentation is
  inside Go. The UI stays on the chat screen: voice turns (user transcript + assistant reply)
  appear as normal messages in that conversation and `reply.*` events stream the answer;
  `voice.transcript {conversationId, text}` reports the recognized user text. When the
  `create_conversation` tool emits `conversation.created {conversationId, title}`, the UI
  refreshes the list and switches to the new conversation. Switching the active conversation
  while the mic is on re-targets the voice session (`EnableMic(newId)`; clearing the active
  conversation turns the mic off).
- Mic on/off semantics: turning the mic **off** (`DisableMic()`) only stops capturing and
  transcribing speech into chat messages — it does **not** stop Lily's current reply, TTS or
  playback, and does **not** end the voice session; the state indicator keeps showing
  `thinking`/`speaking` and then moves to `idle` when the reply finishes. While mic is off
  barge-in is impossible. Turning the mic on while Lily is speaking is allowed and enables
  capture (for barge-in when `bargeIn` is on).
- Session state indicator: `listening → capturing → transcribing → arbitrating → thinking →
  speaking`; the source of truth is `voice.state` events `{state, sessionId, conversationId,
  micEnabled, error?}` from Go, no timers or guesses in the UI. `VoiceIndicator` in the chat
  header shows the state label ("Listening…", "Capturing speech…", "Transcribing…", "Deciding
  how to respond…", "Thinking…", "Speaking…") with "Mic on"/"Mic off" shown independently of the
  turn state, and a dismissible error line; when voice is unavailable it is hidden unless the
  status request failed (then an alert with Retry).
- Barge-in: with `bargeIn=true` and mic on, user speech during `speaking` is captured, transcribed
  and decided (`yield`/`continue`/`retort`; without an arbiter or on decision error it yields
  immediately). AEC removes Lily's own voice from the capture (linear AEC is always on with the mic
  in cgo builds and has no off switch; the noise suppression switch and 0–40 dB level in Settings
  adjust preprocessor suppression); the toggle label is "Voice barge-in (hands-free)" with the hint
  describing speakers or headphones, half-duplex when off and the invisible hardware mute switch. The UI receives `voice.interruption {sessionId, conversationId, decision,
  transcript}` (legacy `emotion`/`style`/`retort` fields were removed; the Go event contract test
  pins the payload fields) and shows a subtle inline indicator ("Barge-in: Lily
  stopped/continued/retorted"). Semantics: `continue` queues the phrase and sends all pending phrases as one batch on
  the natural reply end; `yield` cancels the current reply and sends pending phrases plus the
  current phrase as one batch of user messages; `retort` does the same and the main LLM answers in
  character with the transient retort prompt (an ordinary assistant message). With `bargeIn=false`
  (half-duplex fallback for speakers) frames during `speaking` are dropped.
- **Audio tab (`AudioSettingsSection.tsx`)**: card "Audio devices" (description "Microphone and
  speaker selection, input level test and output volume."). `Microphone (input)` and `Speaker
  (output)` selects (`sm:grid-cols-2`) list `System default` (`""`) first, then the devices from
  `VoiceService.GetAudioDevices()`, with ` (default)` appended to the default device name; a saved
  ID not present in the list (or the current ID while devices are still loading) adds a synthetic
  option "Unavailable device — select another" ("Loading devices…" before the first load settles).
  Hints: "Applies the next time you turn the microphone on." / "Applies to the next voice reply.".
  A device-list error shows inline with "Retry". The meter (`role="meter"`, 0..100,
  `aria-valuenow={Math.round(micLevel * 100)}`) follows `voiceStore.micLevel` from
  `voice.micLevel`; hints: "Microphone is picking up sound." (>3%), "Speak to test the
  microphone.", or "Microphone test is unavailable." when audio is unusable. A monitor error
  (`voiceStore.monitorError`) shows a destructive `role="alert"` line and a "Retry" button that
  starts the monitor again. Output volume slider (0–100% → `playbackVolume`, "Applies to playback
  immediately and is saved automatically." / "Live playback is unavailable in this build; the
  value is still saved.") lives here, below a separator. When voice is unavailable (status or
  device probe `available=false`) the card notes "Voice is unavailable in this build; audio
  devices cannot be listed." and disables the selects and meter. On mount the tab loads devices;
  once loaded and usable it starts the monitor on the current input device; device changes and
  Retry call `startMicMonitor` again (start supersedes in Go; no stop→start race); unmount or
  audio becoming unusable calls `stopMicMonitor`. Device changes persist through the debounced
  settings save (`selectAudioInputDevice`/`selectAudioOutputDevice`).
- Playback volume control (`SetVolume`, slider 0–100% mapped to 0..1) is a setting
  (`playbackVolume`) in the Audio tab: it applies to current playback immediately and persists via
  the 300 ms debounced settings save (the hint says the value is still saved when voice is
  unavailable).
- TTS voice: `ttsVoice` is a free-text field in settings in the MVP (empty = engine/profile
  default; max 100 characters, placeholder "Engine default"); there is no voice list from the
  provider yet — a select replaces it when the provider exposes voices.
- The UI does not block the stream: deltas render incrementally, voice status is a separate
  indicator, the chat stays scrollable.
- Errors (no active STT/TTS profile, provider failure, empty LLM reply, TTS/synthesis failure,
  arbiter failure → yield fallback, `microphone is unavailable: …` from a capture `Read` error,
  which also turns the mic off) are shown by Go: the UI displays the message, the session returns
  to `listening` (or `idle` if mic is off). Mic off never cancels the current reply.
- In an unsupported `!cgo` compilation (builds are CGO-only) `VoiceStatus.available=false`, `GetAudioDevices` returns `{available: false, inputs: [], outputs: []}` and `StartMicMonitor` returns an error: voice
  controls are hidden or disabled based on the backend status, not on a frontend build flag.

### Chat display: sound tags (implemented)

`features/chat/soundTags.ts` hides known TTS sound tags in assistant message bubbles only
(product decision 28):

- `collectSoundTags(snapshot)` returns the union of `capabilities.soundTags` over engines with
  `type === "tts"` (blank duplicates dropped); `[]` when the profiles snapshot is not loaded or no
  TTS engine declares tags (nothing is hidden). `App.tsx` calls `useProfilesStore.load()` on mount
  so the tag list is available to already-rendered bubbles.
- `hideSoundTags(text, { tags, streaming })`: literal, case-insensitive removal of known tags
  (regex-escaped, longest first); arbitrary brackets (`[note]`, `[1]`, links) are preserved. If
  any tag was removed, runs of ASCII spaces/tabs collapse to one space and leading spaces/tabs are
  trimmed; trailing spaces/tabs are trimmed only when a removed tag (or a streaming fragment) was
  at the end; newlines are never touched. When `streaming` is true, a trailing `\[[A-Za-z-]*$`
  that is a prefix of a known tag is hidden so split tags never flash.
- `MessageBubble.tsx` applies the filter via `useMemo` only to assistant messages; emptiness and
  typing dots use the display text; a non-streaming message whose filtered text is blank while the
  raw text is not falls back to the raw text. Stored text, history, `reply.*` payloads and TTS
  input remain verbatim; the store is not mutated.

No extra screens: chat + settings (+ voice controls). Wake-word is future; streaming
STT is future (separate port interface; the current STT pipeline is one request per segment).
Streaming TTS is implemented on the Go side (`StreamingSynthesizer`/`AudioClipStream`; no new UI
state — the existing `speaking` indicator covers it); linear echo cancellation is always on with the
microphone on the Go side (no off switch; `bargeIn` remains the barge-in toggle) and the preprocessor
noise suppression toggle + 0–40 dB level slider live in Settings → Voice (Voice tab);
microphone/speaker selection, the microphone level meter and output volume live in Settings → Audio.

## Tests and checks

- Mandatory: `tsc --noEmit` (types), `npm run lint` (`eslint .`, flat config), `vite build` (build).
- Vitest and frontend tests are **planned**: there is no `vitest` in `package.json`/lock and no test
  files yet. When added — pure logic only: store selectors/reducers, `lib/` utilities, event parsing.
  We do not introduce component or browser e2e tests in the MVP — see [testing.md](testing.md).
- The table-driven Go test conventions (multi-case tables; single-scenario tests may be plain `Test*`; testify; testcontainers planned) apply to Go; we do not bloat
  frontend tests.
- CI builds and lints the frontend in the single Windows CGO-only job `windows-cgo` (`npm ci`,
  `npm run build`, `npm run lint` on Node 26, after generated bindings and alongside Go build/test/lint).
  Other typecheck/test scripts run when they exist in `frontend/package.json`.

```bash
npm run typecheck   # tsc --noEmit
npm run lint        # eslint .
npm run lint:fix    # eslint . --fix
npm run build       # tsc && vite build --mode production
# npm run test      # vitest run — planned, no test runner installed yet
```

## Security and UX basics

- Secrets (API keys) are not stored in the frontend: neither in localStorage nor in the bundle. The UI knows only
  the presence and source (env/`.env`/keyring/none) and whether the keyring is available; values
  are write-only (`SetSecret`) and go through Go to the OS keyring (env/`.env` remain
  fallback/override: `process env > keyring > .env`). Keys are entered per profile under the
  read-only derived key name (`LILY_<TYPE>_<ID>`, e.g. the `llm/openai-main` profile uses
  `LILY_LLM_OPENAI_MAIN`); old generic names (`OPENAI_API_KEY`, `OPENROUTER_API_KEY`) are not used
  or migrated; deleting a profile clears its derived keyring entry in Go; keyring availability
  comes from the snapshot-level probe (`ProfilesSnapshot.keyringAvailable`) which is authoritative
  in `resolveSecretStatus` — see [product-decisions.md](../product-decisions.md),
  [libraries.md](libraries.md), [ADR-0009](../decisions/0009-profiles-and-secrets.md).
- No direct network calls to providers from the browser: all I/O goes through bindings/events.
- Errors of bound methods and `failed` events are shown to the user (toast/inline), without
  unhandled promises; cancellation is an explicit action, not a timeout.
- We do not introduce i18n yet: UI copy is English; Russian localization is future i18n.
- Accessibility baseline: keyboard navigation, visible focus, `aria` states for the voice indicator
  and send statuses.

## Future

- Wake-word, streaming STT, TTS voice picker (free-text `ttsVoice` in the MVP; list when a provider exposes voices); i18n; Discord UI (`IntegrationService`, `features/integrations`); OpenCode as a future app tool/subagent with its own separate dialogue window (claudian-like; not an in-chat screen); Vitest/frontend tests; moving to TypeScript 7 (native compiler) after checking the toolchain.

## Links

- [project-structure.md](../architecture/project-structure.md) — `frontend/`, bindings, build entry points
- [audio-pipeline.md](../architecture/audio-pipeline.md) — voice loop and session states
- [ports.md](../architecture/ports.md) — `ReplyStream` contracts, voice ports and API, settings
- [ADR-0005](../decisions/0005-cgo-audio-build.md) — cgo boundary, per-session VAD, provisioning, CI
- [ui-ux.md](../design/ui-ux.md) — UI/UX design: principles, screens (chat, settings), states, interaction patterns, startup error screen
- [ADR-0006](../decisions/0006-app-tools.md), [ADR-0007](../decisions/0007-barge-in-arbiter.md), [ADR-0008](../decisions/0008-voice-playback-and-event-spool.md), [ADR-0013](../decisions/0013-echo-cancellation.md) — app tools, barge-in mechanics, playback/spool, echo cancellation
- [ADR-0009](../decisions/0009-profiles-and-secrets.md), [ADR-0010](../decisions/0010-decision-model-arbiter.md), [ADR-0011](../decisions/0011-streaming-tts.md), [ADR-0012](../decisions/0012-decision-context-budget.md), [ADR-0014](../decisions/0014-llm-context-budget.md), [ADR-0015](../decisions/0015-audio-devices-and-mic-monitor.md) — engine profiles and keyring secrets, decision-model arbiter and outcome prompts, streaming TTS, decision and LLM context budgets, audio devices and mic monitor
- [libraries.md](libraries.md) — Go dependencies and Wails v3.1.0
- [testing.md](testing.md) — testing approach
