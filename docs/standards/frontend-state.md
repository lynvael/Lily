# Frontend state and synchronization

Status: Current
Scope: frontend state ownership and synchronization — stores and pure state modules, Wails events,
concurrency, stale-response rejection, retry and recovery. Boundaries and bindings:
[frontend.md](frontend.md). Visible behaviour: the design documents ([ui-ux](../design/ui-ux.md),
[chat](../design/chat.md), [settings](../design/settings.md), [voice](../design/voice.md),
[statistics](../design/statistics.md), [journal](../design/journal.md)). Validation:
[settings-contracts.md](../architecture/settings-contracts.md); event semantics:
[conversation-contracts.md](../architecture/conversation-contracts.md),
[voice-contracts.md](../architecture/voice-contracts.md),
[statistics.md](../architecture/statistics.md), [journal.md](../architecture/journal.md).

## State ownership

Stores are Zustand slices of feature state (selectors, no business rules); pure modules hold the
testable state math (all listed pure entries are `node:test`-covered; `activityModel` via the
view/reply-activity/expansion suites; `chatVoice` is not pure and is the chat store's bridge to
`voiceStore`).

| Store | Owns |
|---|---|
| `chatStore` | Active conversation, thread, `streamingMessageId`, error banner, session-only `replyFailures` and `drafts`, `pendingConversationId`, history flags, `failedSends`, `generatingConversationIds`/`generationAnnouncement`, settled reply IDs; delegates to the pure chat modules |
| `voiceStore` | Actual vs desired mic state, `pendingIntentDirection`, `playbackMessageId`/`playbackError`, `statusError` vs runtime `error` (only status Retryable), devices, `micLevel`, `monitorError`; rules in `voiceLifecycle.ts` |
| `settingsStore` | Settings DTO, draft, save queue, diagnostic `error`, optimistic composer `profileSwitch` (`pending`/`target`/`failedTarget`/`error`; `selectLlmProfile`, `dismissProfileSwitchError`, `effectiveDefaultModelArgs`); in-flight batch and unrefreshed successful default-model overlay |
| `profilesStore` | Profiles snapshot, cached secret statuses, reload after mutations, list error text |
| `uiStore` | Screen, theme (`lily.theme`), session-only statistics panel state and width |
| `integrationStore` (planned) | Discord integration state |

Pure modules and the chat bridge:

- Chat (`stores/`, `features/chat/`): reducer (`replyEvent`), activity index upsert/merge
  (`messageActivity`; entries by stable ID, rounds sorted by number), move planning and live/
  snapshot merging (`chatMove`), drafts and failed sends (`chatDrafts`), generating set, marker
  visibility and announcements (`backgroundGeneration`), rename overlay/reconciliation and shared
  1..200-rune validation (`conversationRename`, `lib/conversationTitle`), banner ownership
  (`bannerError`), per-message diagnostics (`replyFailures`), voice guards
  (`chatVoiceCoordinator`; `chatVoice` — the chat store's bridge to `voiceStore`), activity
  projection/model/persistent expansion (`activityView`, `activityModel`, `activityExpansion`;
  UTF-8 byte ranges, legacy/unknown fallbacks, tool metadata/counters, grouping, measured-only
  durations, IDs-only expansion with in-memory fallback), selector states and conflict validation
  (`llmProfileSelector`), latest-request-wins resource (`statsResource`).
- Settings (`features/settings/`, `stores/`): `settingsDraft` (defaults, mapping, sync,
  validators), `defaultModelGroup` (Model/Advanced group with nullable per-field `params`, context
  re-validation), `settingsValidation` (params/prompts → Advanced, `ttsVoice` → Voice, Model Max
  tokens cue, empty LLM profile valid), `profileDialog` (create/edit state, stale guards),
  `settingsSave` (queue keyed by `SETTINGS_FIELD_MAP` whose keys derive `SETTINGS_FIELDS`,
  capability patching, failure operation mapping), `profileSwitch` (switch state, effective-args
  priority, cleanup, patching, settled-failure clearing).
- Voice (`features/voice/`, `stores/`): `voicePanelMode` (voice panel state/visibility for Chat
  inline vs Settings; no Chat compact measurement), `voiceLifecycle` (mic ack/reconcile/
  auto-disable, status fence and patches, interruption clearing).

Storage is restricted to the keys listed in
[frontend.md](frontend.md#module-boundaries-fsd-lite); statistics panel state is session-only.

## Wails event synchronization

- Reply and voice subscriptions are app-level (`useReplyEvents`; `useVoiceEvents` for
  `voice.state`/`transcript`/`interruption`) via `Events.On` from `@wailsio/runtime`; they run
  once at `App` level so a reply survives screen switches and are removed on unmount (`useEffect`
  cleanup). `voice.micLevel` is subscribed only in the small meters through shared ref-counted
  `useVoiceMicLevelEvents` (Chat dashed, Settings panel, Audio-tab), never at `App` level; the
  first mount resets `micLevel`/`monitorError` and subscribes, and the last unmount unsubscribes.
- `conversation.created`: a legacy event without move metadata selects the new conversation before
  reloading the list. A move notification (`messageId` or `messages` present) is handled
  synchronously by `chatStore` before awaiting sidebar reload or voice coordination; duplicate
  destination notifications are ignored.
  - Active origin (no newer guarded navigation): one transition installs destination ID, title and
    snapshot (text path), replaces optimistic user messages, and preserves `streamingMessageId`
    (from `messageId`, or a pending/streaming assistant in the snapshot when selected while
    streaming). Older origin messages and context occupancy are not copied;
    `voiceTurnConversationId` transfers; obsolete history/selection requests are invalidated and
    terminal reconcile is scheduled through the single-fetch scheduler. A snapshot-less (voice)
    move keeps the live prefix and optimistic batch until the authoritative `GetConversation`
    load merges.
  - Background generation never steals focus: sidebar membership, tombstones and failed-send
    cleanup update without switching the active conversation.
  - `originDeleted`: origin tombstoned and removed from sidebar, `failedSends` and pending
    selection without the ordinary delete workflow or mic shutdown; a surviving origin keeps its
    sidebar entry (next history load shows the earlier messages).
  - Late origin `reply.*` for the moved reply ID are ignored. The mic target transfers before the
    sidebar reload so destination `voice.state` does not retarget to the origin;
    `transferConversationTarget` moves an active desired mic only while mic is desired and the
    target is still origin or null, never disables the mic, and keeps a newer explicit target.
- `chatStore.applyReplyEvent` updates generation tracking for every conversation before the
  inactive filter, then ignores non-active conversations for the feed; switching clears
  `streamingMessageId` and loads stored messages. `reply.activity` with no message ID or empty
  entries/rounds is ignored before generation tracking. Activity events are non-terminal
  (mark/keep generating like delta/reasoning/tool), except one arriving after the terminal event
  updates the settled message's activity without reopening generation or `streamingMessageId`.
  Live voice reasoning/tool/activity use the same handlers as text.

## Background generation tracking

Visible marker, tooltip and announcement copy: [chat.md](../design/chat.md#conversation-list).

- `generatingConversationIds` includes every active or pending reply, including the active
  conversation; `showGeneratingMarker` hides the marker on the active row and on busy
  (pending/delete) rows. State is independent of `streamingMessageId`, which tracks only the
  active feed.
- Marked on send start, non-terminal reply events with a message ID from any conversation (before
  the active filter; tombstoned/deleted ignored), and leaving a previously active conversation
  that is still streaming or generating (with a polite announcement). Cleared on terminal
  `reply.done`/`failed`/`cancelled`, delete and send failure; an exchange move transfers the
  origin's state to the destination.
- Changes compare previous/next lists and store one polite announcement
  (`generationAnnouncement` `{seq, text}`) in the sidebar's single `role="status"` region:
  `Generating reply in "<title>"` / `Reply finished in "<title>"`, title-less variant, plural
  counts for several conversations. Navigation alone never re-announces; no-change events
  announce nothing.
- `voice.state` drives actual state, `playbackMessageId` and errors; `micEnabled=false` clears
  desired on (auto-off) even with an empty error unless a newer pending enable is in flight; a
  newer state event or capture failure wins over an older mic ack. `voice.micLevel` is an ephemeral
  normalized `[0,1]` sample, never spooled.
- `voice.transcript` adds an optimistic user message (`temp_voice_` id, dedupe) and reconciles on
  the terminal voice-turn `reply.*` from `GetConversation`; live reasoning/tool/activity still
  arrive through `reply.*`, the snapshot stays authoritative.

## Reply event reducer

`stores/replyEvent.ts` holds the pure reducer behind `chatStore.applyReplyEvent`.

- `reply.reasoning` appends `delta` to `message.reasoning`.
- `reply.tool` upserts by `id` in `message.toolCalls`; a running call gains final status, result
  and duration from the next snapshot.
- `reply.activity` upserts changed `entries` by stable ID and `rounds` by number onto
  `message.activity` (version-1 index created when absent; existing entries never reordered;
  duplicate IDs idempotent); settled messages keep status/`updatedAt`, live ones become or remain
  `streaming`; empty payloads are no-ops; terminal events preserve the activity index they carry.
- Terminal events settle still-running calls to `failed` (`isError: true`) or `cancelled`;
  terminal `stats` merge into the message and update `Conversation.context` (occupancy from the
  last assistant message with stats; terminal `stats` optional). An event before the snapshot
  synthesizes the assistant message with normalized empty defaults. Semantics:
  [conversation-contracts.md](../architecture/conversation-contracts.md#chat-ui-contract);
  rendering: [chat.md](../design/chat.md#reply-activity).

## Chat history and snapshot races

- `sendMessage` resolves `false` (refused) before `messagesLoaded` or while the active
  conversation is pending deletion or tombstoned; the composer restores its draft when refused. A
  locked conversation disables the composer and header Stop.
- `messagesLoaded` distinguishes loaded (possibly empty) from unloaded/failed; `historyError`
  renders an alert + Retry (`retryLoadMessages`); `historyFetching` disables Retry and shows
  "Loading history…" while a fetch is in flight.
- A single snapshot-fetch scheduler runs one authoritative fetch (initial load or reconcile) plus
  one coalesced pending refresh marker; switching invalidates the in-flight fetch and may start a
  new RPC while it settles; reconcile waits while sending, streaming or a voice turn is active.
- Snapshots never overwrite live-touched messages (`liveMessagesVersion`, `mergeSnapshotMessages`);
  an assistant stream overlapping a load is marked so its terminal event requests reconcile (the
  live copy may lack earlier reasoning/tool artifacts). Activity merges by stable ID/number:
  snapshot order wins, live-only entries/rounds appended, conflicting entries prefer live only when
  the live message was touched after the snapshot fetch began (`mergeActivityIndex`); unknown
  future index versions pass through unchanged and are interpreted only at render time.
- Banners carry source identity (`bannerError.ts`): a successful history or list reload clears
  only its own banner, never a newer unrelated error. `reply.failed` with `messageId` records a
  session diagnostic in `replyFailures` and shows under that message without a banner; a
  message-less `reply.failed` sets the `reply.generate` banner. Diagnostics survive reconcile,
  follow mapped message IDs on exchange moves and are removed on conversation delete (tombstoned
  move origins mirror failed-send retention).

## Tombstones and deletion

- Deleting tombstones the conversation: late events/actions are refused and stale list responses
  cannot resurrect it. An origin auto-deleted by an exchange move is tombstoned on the move
  notification without the delete workflow or mic shutdown.
- Delete invalidates the conversation's fetch and pending reconcile before `disableMic` on the
  deleted active conversation, then clears the thread; delete success removes its session
  `replyFailures`, drafts and failed sends.
- Deleting the active conversation turns the mic off before clearing the thread; deleting a
  pending switch target invalidates that selection and re-guards the active conversation (or turns
  the mic off when none is active).

## Conversation rename

Visible editor, validation copy and focus: [chat.md](../design/chat.md#conversation-list).

- `chatStore.renameConversation(id, title)` resolves `false` for a deleting/tombstoned/unknown
  conversation or invalid input (`validateConversationTitle`: trimmed 1..200 runes); an unchanged
  trimmed title resolves `true` without a call. Backend errors set the chat `ErrorBanner` and
  resolve `false`.
- Success stores a pending `{title, updatedAt}` overlay, applies it optimistically to the summary
  list (title, `updatedAt`, re-sort newest first) and closes the editor only after the store
  confirms success. `loadConversations` re-applies overlays over responses predating the rename
  and drops one once the response carries the new title; deleting or tombstoning drops it.

## Failed-send retention

- `failedSends: Record<string, FailedSend>` `{conversationId, text, error, restored?}`; session-only
  `drafts: Record<string, string>` per conversation (isolated by conversation, kept across
  Chat/Settings switches, never persisted). Copy and layout:
  [chat.md](../design/chat.md#sending-failures-and-retention).
- A non-active, non-tombstoned rejection keeps trimmed `text` and error without a banner; an
  active rejection drops the optimistic message, sets the banner and restores trimmed text into
  that conversation's draft only when empty (a newer draft is never overwritten); tombstoned
  conversations are never retained.
- A retained failure restores into the draft on return only when empty (a non-empty draft is never
  overwritten; the error still shows from the record), is marked `restored` so a later empty draft
  does not restore again, and stays as the inline error until dismiss or resubmit
  (`clearFailedSend`; `sendMessage` deletes `failedSends[activeConversationId]` at submit).
- A refused send restores only into its originating conversation's draft while empty and not
  tombstoned. Deleted/tombstoned conversations never restore drafts or errors: delete success
  clears retention and draft; an in-flight delete keeps them so a failed delete can restore; a
  tombstoned move origin clears its draft; the inline error stays hidden while locked.

## Voice store guards

Visible guard behaviour (target-row spinner, `aria-busy`, "Switching…"):
[voice.md](../design/voice.md#mic-onoff-semantics),
[chat.md](../design/chat.md#conversation-list).

- `chatStore` never imports `voiceStore`; its voice orchestration goes through `chatVoice.ts`,
  which reads `voiceStore` for the pure guards in `chatVoiceCoordinator.ts` over a narrow
  snapshot (`busy`, `micActive`, `conversationId`, `desiredConversationId`, guard and disable
  calls).
- `voiceStore` separates actual `micEnabled`/`conversationId` (`GetVoiceStatus`/`voice.state`)
  from logical `micDesired`/`desiredConversationId` (true while the user wants the mic on,
  including a pending open); also `playbackMessageId`, `playbackError` (failed `stopPlayback`,
  dismiss only), `pendingIntentDirection` (`enable`/`disable`/null), `statusLoaded`/`loading`.
  Panel on = `micDesired || micEnabled`; a pending disable stays off via `busy`.
- `voiceLifecycle.ts`: a `true` ack confirms capture only if no newer state event arrived; a newer
  actual state or capture failure wins; a different actual conversation reconciles desired to it.
  A stale or superseded `SetMicIntent` returns `false` without error (`ErrEnableSuperseded` maps
  to `false`), never `true`; stale/superseded attempts are ignored. A current `false` result is
  not a failure and reconciles desired to actual; a current thrown error surfaces in `error` and
  reconciles desired to actual. `micEnabled=false` auto-disables desired even with an empty error
  unless a newer pending enable exists; a newer status request supersedes older ones and a
  response is stale when any lifecycle revision started after the request; status success carries
  `conversationId` and `playbackMessageId`, failure sets `available=false`; interruption clears
  on idle/listening/capturing/transcribing.
- `statusError` (failed `GetVoiceStatus`) stays separate from runtime `error` (`voice.state`/mic
  intent) and `playbackError`, so only a status failure offers `Retry`; audio device/monitor/
  live-volume failures stay in their own fields/state and never appear in `voice.state`.
  Monitor start/stop never reset active `micLevel` (backend owns final zero and source handover).
- Intent sequences are a positive safe high-water in localStorage `lily.micIntentSequence`,
  floored by `Date.now() * 1000` so a renderer reload exceeds the backend's last accepted
  sequence.
- `selectConversation` first calls `chatVoice.guardConversationTarget(id)`; when a guard promise
  is needed it sets `pendingConversationId`, awaits, and commits only if the selection is still
  current and the guard resolved `true`. The guard returns `null` when safe, else a promise
  waiting for/requesting the authoritative ack (Off when desired off, enable/re-target when
  desired on).
- Startup auto-selection of the first conversation passes `skipVoiceSync: true` (unless a voice
  intent is in flight) so status-only `micEnabled` does not retarget the mic. Deleting a pending
  target invalidates that selection and re-guards the active conversation (or turns the mic off
  when none is active); deleting the active conversation turns the mic off before clearing the
  thread. `transferConversationTarget` moves a desired-on mic from a moved origin to the
  destination (newer or already-changed target never overwritten; never disables the mic).

## Settings draft and autosave

Visible save states, footer priority and copy:
[settings.md](../design/settings.md#auto-save-and-footer).

- Edits debounce 300 ms (`SETTINGS_SAVE_DEBOUNCE_MS`; no Save button) and flush on leaving
  Settings or `beforeunload`. Voice capability switches (`microphoneEnabled`, `lilyVoiceEnabled`)
  and the composer LLM profile selector flush immediately through the same serialized queue
  (`queue({defaultModel}, true)` for the selector), never a direct backend write; profile
  create/update/delete and secret set/clear are immediate. After a batch with a successful
  capability write, committed capability values are patched even if the following `GetSettings()`
  refresh fails. Immediate off gestures call `disableMic` (microphone off while voice is available
  and capture is active/desired/pending) or `stopPlayback(playbackMessageId)` (Lily's voice off
  while playback is active) in the Voice settings without waiting for the save; a failed save
  stays visible/retryable in the footer.
- Saves are serialized batches (one at a time, latest value wins); successful writes are never
  requeued; in-flight edits are protected.
- Statuses `idle`, `pending`, `saving`, `write-failed`, `refresh-failed`, `saved`. Dismissing error
  text never implies success: a failed write or post-write reload keeps a non-Saved status and
  Retry. The footer `ErrorNotice` is `role="none"` inside the footer `role="status"`; failures map
  to `settings.save`/`settings.refresh`, and after dismissal the footer keeps its fallback text
  with the outline Retry. Retry repeats only failed fields or the refresh; the next edit also
  retries failed fields. A failed `getSettings()` re-read after successful writes offers
  refresh-only Retry (no writes resent). Invalid values are not sent.
- The draft re-syncs from re-read `GetSettings()` without overwriting edits made meanwhile;
  explicit `llmProfileId` edits (`explicitProfileEdited`) override the pending composer target in
  `effectiveLlmProfileId` (explicit draft id → pending target → draft id), used by Model's select,
  context window, validation and `useDefaultModelController`. Advanced params must satisfy
  `maxTokens <= floor(contextWindow/4)` with materialized default 2048 when empty (blocks saving).
  Model and Advanced edits build one complete default-model group and one `UpdateDefaultModel`
  payload; an empty LLM profile is valid.
- **Composer global LLM profile switch:** `profileSwitch` (`{pending, target, failedTarget,
  error}`) is optimistic UI state separate from committed settings. `selectLlmProfile(profileId)`
  starts from effective args, replaces only `llmProfileId` (prompt and nullable params preserved,
  stop array copied), and queues the default-model update with an immediate flush. The selector
  stays enabled while pending (rapid switches, last wins, `aria-busy`); every request has an id
  and only the latest settles visible state — an older completion/failure cannot roll back a
  newer choice or show a stale failure. A queued selector waiter dropped by a newer batch is
  superseded/cleared without touching the latest request.
- **Effective default-model args priority:** `pending` → explicitly tracked `inFlight` batch →
  `failed` default-model retry → unrefreshed successful overlay → committed `settings.defaultModel`;
  pending/in-flight prompt and nullable params are preserved; args are cloned per selector write.
- **Target-profile validation:** before queuing, the selector checks the target profile's
  quarter-window against current Max tokens (materialized default 2048 when empty). A conflict
  blocks before queuing or param change and shows an inline dismiss-only `role="alert"`
  ("Switching to <label> allows at most N Max tokens … Lower Max tokens in Settings → Advanced
  first."); the error is reference-cached to settings/snapshot/profileSwitch objects so it clears
  when any changes, and it does not discard an earlier failed-switch retry intent.
- **Selector failure cleanup and rollback:** a failed selector write rolls visible selection back
  to the committed profile and shows an inline `settings.save` `ErrorNotice` with `Retry`
  (re-attempts the failed profile) and `Dismiss`. Cleanup neutralizes matching failed/queued
  `pending.defaultModel` edits for the rolled-back target: restores the committed id while
  preserving prompt/params (drops an edit equal to committed), keeps different explicit profile
  ids and other pending fields, and skips cleanup when a newer selector owns the queued id so
  later unrelated Settings edits cannot reactivate the rolled-back profile. Other failed fields
  stay in the Settings queue/footer; unrelated batch failures never appear as selector errors.
- **Successful write with failed refresh:** a successful selector write patches the committed
  selection (when the default-model write succeeded and nothing failed) and records an
  `unrefreshedDefaultModel` overlay used by effective args, selector validation and the next
  switch. The overlay clears on a successful `GetSettings()` refresh or load; a refresh-only
  failure keeps its retry in the Settings footer. A later non-selector successful default-model
  write clears a settled selector `failedTarget`/`error` without clearing an active pending
  switch.
- **Settings integration:** during a pending switch, Settings → Model shows the effective pending
  profile and prompt/param edits carry the pending target. An explicit Settings profile choice
  (previous committed or a third profile) sets `explicitProfileEdited`, stays visible and saves
  without silent rewrite.
- **Gating:** while `profileSwitch.pending`, Chat blocks new text submission (Send disabled, Enter
  ignored, draft preserved, `aria-describedby`/Send title "Applying the selected LLM profile…") and
  new mic capture (`Dictate` disabled with the same reason); active capture/Stop, `Stop playback`,
  Settings actions and running turns stay usable. An ongoing capture can still read the old
  backend profile at turn start — accepted race, no backend coordination.

## Profile store and forms

- `profilesStore` keeps snapshot (`profiles`, `engines`, `keyringAvailable`), caches secret
  statuses and reloads after mutations. `EngineProfilesCard` stays mounted on other tabs so inline
  create and secret inputs survive tab switches. Editing opens a controlled Radix `Dialog`:
  create success transitions to the edit dialog with "Profile saved."; edit save stays open with
  "Profile saved."; stale save completions for a closed or other selection are ignored;
  `syncEditingProfile` updates the selected profile only from a settled error-free snapshot and
  prevents a stale snapshot from overwriting the saved selection. Form or secret busy state blocks
  dismissal (Esc/close) and duplicate submits; outside dismissal is prevented; focus is trapped
  and restored to the Edit trigger or `Add profile`. Cancel/Close discards only unsaved fields;
  immediate secret Set/Clear are independent and persisted. Error surfaces and retry:
  [Errors and diagnostics](#errors-and-diagnostics). Visible states:
  [settings.md](../design/settings.md#engine-profiles-tab).
- `profileParams.ts`/`profileSecrets.ts` hold form logic: derived key name read-only in create and
  edit; missing descriptor keeps existing params with inline error and Save/Create disabled;
  `buildProfileParams` emits explicit `true`/`false`; schema defaults prefill a new profile; an
  absent stored numeric/integer value stays empty when editing and empty fields are omitted from
  saved params (clearing `context_window` saves without the key — "no trimming",
  [ADR-0014](../decisions/0014-llm-context-budget.md)); `step` only sets the number input
  attribute (no client step validation).

## Statistics resource

- `statsResource.ts`/`useStatsResource.ts`: pure latest-request-wins resource with its own
  sequence, stale-response/stale-failure ignore and `invalidate`. `StatsPanel` runs two
  independent instances (`getDialogueUsage` summary, `getDialogueMessages` Messages block), so one
  failure or stale response never crosses resources. Error states are separate `ErrorNotice`
  operations (`statistics.summary`/`statistics.messages`) with independent local `Retry` calls
  reloading only their own resource; during retry the notice stays mounted with the retained
  diagnostic and a disabled `Retry` (`Retrying…`, `aria-busy`) until the promise settles.
- `uiStore` holds session-only `statsPanelOpen`, `statsPanelSelection` and `statsPanelWidth`;
  `chatStore` merges `Conversation.context` for the composer context indicator (design:
  [statistics.md](../design/statistics.md#data-lifecycle)).
- `statsFormat.ts`, `statsSeries.ts` and `statsTheme.ts` are pure: formatting rounds for display
  only; storage stays integer micro-USD and milliseconds; unknown values render as `—` or stay
  hidden, never `0`.

## Journal stream controller

- `features/journal/journalStream.ts` exports `JournalStream` and `useJournalStream(source)`
  (`{state, setPaused, retryLoad, retryLive}`); its constants hold the limits shown in
  [journal.md](../design/journal.md#polling-live-updates-follow-and-pause).
- The controller loads the tail, backfills older chunks from offset 0, parses in slices with idle
  yields and runs a single-flight poll, suspended while the window is hidden and resumed
  immediately; error backoff is `min(4000, max(1500, delay*2))`, reset on success; a missing
  current file yields `noFile` with continued polling.
- Rotation on `batch.rotated`, a changed generation or `liveOffset > fileSizeBytes` pushes a
  rotation item, sets `rotating` for 700 ms and resets offset and generation. Pause buffers raw
  lines up to 5000 lines / 512 KiB; overflow drops the buffer; resume reloads the tail on overflow
  or `pausedRotation`, else appends the buffered lines. The previous-log snapshot polls every
  1500 ms with `maxBytes: 1` and a replacement note.
- `useJournalWindowBounds` persists geometry to `lily.journal.bounds` debounced 300 ms;
  `useVirtualWindow(rowCount, element)` uses `scrollTop`/`clientHeight` plus `ResizeObserver`.

## Errors and diagnostics

Shared error policy (closed `FailureOperation` set, English explanation/action copy, bounded
diagnostic extraction, `ErrorNotice`): [frontend.md](frontend.md#security-and-frontend-rules).
State-specific retry and announcement rules:

- Diagnostics reject blank/"Unknown error" and keep only an original message string capped at
  2048 code points; tests assert explanations never infer causes from diagnostic text.
  `ErrorNotice` defaults to `role="alert"`, uses `role="none"` inside ancestor live regions
  (footer status, message log), and shows `Retrying…`/`aria-busy` while a Retry is pending.
- Chat banner (`UiFailure | null`) offers Retry only for `history.load`/`conversation.list` reads;
  mutations, send, cancel and message-less `reply.generate` have none. Retained send errors are
  local (`conversation.send`, dismiss only). Per-reply diagnostics are session-only, never cross
  conversations, follow exchange moves and are removed on delete; they have no Retry until item
  43.
- Voice: `statusError` (`voice.status`) is Retryable; runtime `error` (`voice.runtime`) and
  `playbackError` (`voice.stopPlayback`, "Could not stop Lily's speech." / "Try again from the
  voice controls.") are dismiss-only, with `stopPlayback` ignoring stale failures by attempt
  counter. Audio device/monitor/volume failures stay local to the Audio card with local Retry
  (`audio.devices`/`audio.monitor`/`audio.volume`); volume failures guard stale attempts.
  Committed `microphoneEnabled` off suppresses the Audio-tab monitor and disables the microphone
  select/meter (`Microphone is off in Settings → Voice.`); output controls stay usable.
- Failed composer selector writes show inline `settings.save` `ErrorNotice` with `Retry`/`Dismiss`
  in the selector area (never the Settings footer); a quarter-window conflict is a dismiss-only
  inline `role="alert"`; the Settings footer keeps its own retries.
- Settings footer failure operations come from save status (`Retry` repeats only failed fields or
  the refresh); load uses `settings.load`. Profile surfaces:
  `profiles.load` has reload-only Retry (including the local reload-after-save error in the edit
  dialog, never resubmitting the save, keeping dialog and input); `profiles.save`/`profiles.delete`
  have no Retry button (Save/Create or Delete remains; a delete/in-use failure keeps confirmation
  and profile); `secret.set`/`secret.clear` Retry only while the input key or stored key permits a
  meaningful repeat; client validation inline. Journal: `journal.init`, `journal.read`,
  `journal.level`, `journal.location`; open-location ignores stale responses via an attempt counter
  and clears/invalidates on source change; startup uses `startup` with no Retry. Journal log
  records stay verbatim and are not `UiFailure` text.

## Verification and pending gates

- The pure state modules listed in [State ownership](#state-ownership) are covered by `node:test`
  suites under `frontend/tests/` (also `uiFailure`, `conversationTitle`, `journalFormat` and the
  activity event/view/model/expansion suites).
- Pending: no DOM/React runner or Vitest yet; component-level state behaviour (history scheduler,
  failed-send retention, voice guards in components, profiles store/dialog, `ErrorNotice` live
  regions and focus, Journal controller) is verified by review and manual checks — policy in
  [testing.md](testing.md).

## References

- [frontend.md](frontend.md) — architecture, boundaries, bindings, Wails contract, mock parity
- [settings-contracts.md](../architecture/settings-contracts.md);
  [conversation-contracts.md](../architecture/conversation-contracts.md);
  [voice-contracts.md](../architecture/voice-contracts.md);
  [statistics.md](../architecture/statistics.md); [journal.md](../architecture/journal.md)
- [ui-ux.md](../design/ui-ux.md), [chat.md](../design/chat.md), [settings.md](../design/settings.md),
  [voice.md](../design/voice.md), [statistics.md](../design/statistics.md),
  [journal.md](../design/journal.md)
- [ADR-0014 LLM context budget](../decisions/0014-llm-context-budget.md),
  [ADR-0016 dialogue statistics](../decisions/0016-dialogue-statistics.md),
  [ADR-0017 journal window and JSONL log](../decisions/0017-journal-window-and-jsonl-log.md),
  [ADR-0020 per-message statistics](../decisions/0020-per-message-statistics.md),
  [ADR-0022 lively chat rendering](../decisions/0022-lively-chat-rendering.md),
  [ADR-0023 move the active exchange](../decisions/0023-move-exchange-on-create-conversation.md),
  [ADR-0026 voice capabilities, playback suppression and conversational metering](../decisions/0026-voice-capabilities-playback-suppression-and-metering.md),
  [ADR-0027 reply activity and provider-independent TTS](../decisions/0027-reply-activity-and-provider-independent-tts.md)
