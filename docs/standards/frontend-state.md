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
testable state math (`node:test`-covered where marked).

| Store or module | Owns |
|---|---|
| `chatStore` | Active conversation, thread, `streamingMessageId`, error banner (a `UiFailure` or null), session-only `replyFailures` keyed by assistant message id, `pendingConversationId`, history flags, `failedSends`, session-only per-conversation `drafts`, `generatingConversationIds` and `generationAnnouncement`, settled reply IDs for late activity updates; delegates reply transitions to `replyEvent.ts`, activity upserts to `messageActivity.ts`, conversation moves to `chatMove.ts`, draft/failed-send helpers to `chatDrafts.ts`, background-generation tracking to `backgroundGeneration.ts`, rename overlays to `conversationRename.ts`, banner ownership to `bannerError.ts` and reply-failure tracking to `replyFailures.ts` |
| `voiceStore` | Actual vs desired mic state, `pendingIntentDirection`, `playbackMessageId`/`playbackError`, separate `statusError` (failed status request, the only voice Retry) and `error` (runtime `voice.state`/mic-intent failure), devices, `micLevel`, `monitorError`; live rules delegated to `voiceLifecycle.ts` |
| `settingsStore` | Settings DTO, draft, save queue, diagnostic `error` text, and the optimistic composer `profileSwitch` state (`pending`/`target`/`failedTarget`/`error`) with `selectLlmProfile`, `dismissProfileSwitchError` and `effectiveDefaultModelArgs`; tracks the in-flight batch explicitly and the unrefreshed successful default-model overlay |
| `profilesStore` | Profiles snapshot, cached secret statuses, reload after mutations, list error text |
| `stores/bannerError.ts` (tested) | Pure banner ownership tracking (`history`, `conversation-list`) so a successful reload clears only the failure it owns |
| `stores/replyFailures.ts` (tested) | Pure session-only reply diagnostic map keyed by message id: record/clear bounded diagnostic, transfer on exchange move, remove on conversation delete |
| `uiStore` | Screen, theme (`lily.theme`), session-only statistics panel state and width |
| `integrationStore` (planned) | Discord integration state |
| `stores/replyEvent.ts` (tested) | Pure reply-event reducer used by `chatStore` |
| `stores/messageActivity.ts` (tested) | Pure activity index upsert/merge: entries by stable ID (incoming appended, existing replaced), rounds by valid number sorted; `mergeActivityIndex` keeps snapshot order and prefers live only for live-touched replies, preserves unknown versions |
| `stores/chatMove.ts` (tested) | Pure conversation-move planning (`planConversationMove`), live/snapshot merging (`mergeLiveMessage`, `mergeSnapshotMessages`, including activity index merge) and stale-move helpers |
| `stores/chatDrafts.ts` (tested) | Pure per-conversation draft helpers (`setConversationDraft`, `restoreConversationDraft`, `removeConversationDraft`, `restoreFailedSendOnActivation`, `resolveFailedSend`) |
| `stores/backgroundGeneration.ts` (tested) | Pure generating-conversation set transitions (`markGenerating`, `clearGenerating`, `applyReplyEventToGenerating`, `transferGenerating`, `isGenerating`, `showGeneratingMarker`) and polite announcement phrasing (`describeGeneratingChange`) |
| `stores/conversationRename.ts` (tested) + `lib/conversationTitle.ts` (tested) | Pure optimistic rename application/re-sort, stale-list reconciliation overlay and shared title validation (trim, 1..200 runes; also used by the mock) |
| `stores/chatVoiceCoordinator.ts` (tested) + `chatVoice.ts` | Pure voice-guard orchestration; `chatVoice.ts` is the single binding that reads `voiceStore` |
| `stores/settingsSave.ts` (tested) | Pure save-queue helpers keyed by typed `SETTINGS_FIELD_MAP` (its keys derive `SETTINGS_FIELDS`), successful capability patching (`applySuccessfulCapabilities`) and failure operation mapping (`settings.save`/`settings.refresh`) |
| `stores/profileSwitch.ts` (tested) | Pure global LLM profile-switch state/target transitions, latest-request settlement, effective default-model args priority (`pending` → in-flight → failed → unrefreshed successful overlay → committed), frozen-arg copies (`withProfileId`, nullable params, stop copy), failed-switch cleanup for failed/queued default-model edits, successful default-model patching and settled-failure clearing |
| `stores/voiceLifecycle.ts` (tested) | Pure mic-intent ack confirmation/stale/superseded rules, actual-state reconcile, auto-disable clear rule, status response fence/success/error patches, interruption clearing on idle/listening/capturing/transcribing |
| `features/voice/voicePanelMode.ts` (tested) | Pure voice control visibility/layout/plain-text, Chat inline action states (`dictate`/`recording`/`stopping`/`connecting`/`cancelling`, `micPressed` null in Chat vs Settings toggle `aria-pressed`, labels/reasons, destructive recording indicator), connecting/cancelling/stopping labels, meter and error visibility, `Stop playback` visibility, interruption display; no Chat compact measurement/threshold |
| `features/chat/activityView.ts` (tested) | Pure canonical-message to activity projection: UTF-8 byte-range slicing, final/commentary/provisional bubble text, legacy and unknown-kind/version fallbacks, tool metadata/counters inputs |
| `features/chat/activityModel.ts` (covered via view/reply-activity/expansion tests) | Pure summary/current-operation/counter/error model, entry rows, adjacent action grouping, duration formatting (only measured) and copy targets |
| `features/chat/activityExpansion.ts` (tested) | Pure persistent expansion state for `lily.chat.activityExpansion` keyed by message/group/detail IDs (summary flag and ID lists only), sanitizing, toggles, read/write failures falling back to in-memory |
| `features/chat/llmProfileSelector.ts` (tested) | Pure composer LLM profile selector options/labels/titles, disabled/placeholder states, optimistic pending value/busy, and target-profile quarter-window Max tokens conflict validation |
| `features/settings/settingsDraft.ts` (tested) | Pure settings defaults, mapping, sync, validators |
| `features/settings/defaultModelGroup.ts` (tested) | Pure default-model group serialization across Model and Advanced (`llmProfileId`, `systemPrompt`, `params` with nullable per-field params) and context-window re-validation |
| `features/settings/settingsValidation.ts` (tested) | Pure tab validation ownership: parameter and prompt errors → Advanced, `ttsVoice` → Voice, Model Max tokens context cue, empty LLM profile valid |
| `features/settings/profileDialog.ts` (tested) | Pure profile create/edit/dialog state: create success transitions to edit, edit save stays open, stale save/snapshot guards |
| `features/chat/statsResource.ts` (tested) | Pure latest-request-wins resource |

Settings persist only through Go (`SettingsService`), never `localStorage`; browser storage keys
are limited to `lily.theme`, `lily.journal.bounds`, `lily.micIntentSequence` and
`lily.chat.activityExpansion` (expansion state: summary flag and group/detail IDs per message
only, never payloads or text); statistics panel state is session-only.

## Wails event synchronization

- Reply and voice subscriptions are app-level (`useReplyEvents`, `useVoiceEvents` for
  `voice.state`/`transcript`/`interruption`); `Events.On` subscriptions unsubscribe in
  `useEffect`. `voice.micLevel` is subscribed only in the small meter components through the shared
  ref-counted `useVoiceMicLevelEvents` (`features/voice/useVoiceMicLevel.ts` — Chat dashed meter,
  Settings panel meter and Audio-tab meter), not at `App` level;
  its last unmount unsubscribes and resets `micLevel`/`monitorError`.
- `conversation.created` from `create_conversation`: a legacy event without move metadata selects
  the new conversation before reloading the list (`selectConversation(id)` then
  `loadConversations()`). A move notification (`messageId` or `messages` present) is handled
  synchronously by `chatStore.handleConversationCreated` before awaiting the sidebar reload or
  voice coordination; duplicate destination notifications are ignored.
  - Active origin (no newer guarded navigation): one transition installs the destination ID, title
    and snapshot (text path), replacing optimistic user messages and preserving
    `streamingMessageId` (from `messageId`, or a pending/streaming assistant in the snapshot when
    selected while streaming); older origin messages and context occupancy are not copied;
    `voiceTurnConversationId` transfers; obsolete history/selection requests are invalidated and
    terminal reconcile is scheduled through the single-fetch scheduler. A snapshot-less (voice)
    move keeps the live prefix and optimistic batch until the authoritative `GetConversation`
    load merges (`chatMove.ts` helpers).
  - Background generation never steals focus: sidebar membership, tombstones and failed-send
    cleanup update without switching the active conversation.
  - `originDeleted`: the origin is tombstoned and removed from sidebar, `failedSends` and pending
    selection without the ordinary delete workflow or a mic shutdown; a surviving origin keeps its
    sidebar entry (its next history load shows the earlier messages).
  - Late origin `reply.*` events for the moved reply ID are ignored; the mic target is transferred
    before the sidebar reload, so `voice.state` for the destination does not retarget back to the
    origin. An active mic desired on the origin is moved to the destination through
    `chatVoice.transferConversationTarget(originId, destinationId)` (only while mic is desired and
    the target is still origin or null; never disables the mic; a newer explicit target is kept).
- `chatStore.applyReplyEvent` updates background-generation tracking for every conversation before
  the inactive filter, then ignores non-active conversations for the feed; switching clears
  `streamingMessageId` and loads stored messages. `reply.activity` events with no message ID or
  empty entries/rounds are ignored before generation tracking; activity events are non-terminal
  (mark/keep generating like delta/reasoning/tool) except that an activity event arriving after the
  reply's terminal event updates the settled message's activity without reopening generation or
  `streamingMessageId` (`settledReplyMessageIds`). Live voice `reply.reasoning`/`reply.tool`/
  `reply.activity` use the same handlers as text turns.

## Background generation tracking

Visible marker, tooltip and announcement copy: [chat.md](../design/chat.md#conversation-list).

- `generatingConversationIds` lists every conversation with an active or pending reply, including
  the active one; `showGeneratingMarker` hides the marker on the active row and on busy
  (pending/delete) rows. State is independent of `streamingMessageId`, which only tracks the
  active feed.
- Marking happens when a send starts, when non-terminal reply events with a message ID arrive (from
  any conversation, before the active filter; events for tombstoned/deleted conversations are
  ignored), and when the user leaves a previously active conversation that is still streaming or
  generating (with a polite announcement). Clearing happens on terminal `reply.done`/`failed`/
  `cancelled`, delete, and send failure; an exchange move transfers the origin's state to the
  destination.
- Every change compares the previous and next list through `describeGeneratingChange` and stores
  one polite announcement (`generationAnnouncement` `{seq, text}`) in the sidebar's single
  `role="status"` region: `Generating reply in "<title>"` / `Reply finished in "<title>"`, a
  title-less variant, and plural counts for several conversations. Navigation alone does not
  re-announce and repeated events that do not change the list produce no announcement.
- `voice.state` drives actual state, `playbackMessageId` and errors; a `micEnabled=false` event
  clears desired on (auto-off) even with an empty error unless a newer pending enable is in flight,
  and a newer state event or capture failure wins over an older mic ack. `voice.micLevel` is an
  ephemeral normalized `[0,1]` sample, never spooled.
- `voice.transcript` adds an optimistic user message (`applyVoiceTranscript`, `temp_voice_` id,
  dedupe) and reconciles on the voice-turn terminal `reply.*` from `GetConversation` (voice
  reasoning/tool/activity also arrive live through `reply.*`; the snapshot remains authoritative
  for reconciliation).

## Reply event reducer

`stores/replyEvent.ts` exports `applyReplyEventToMessages`, `applyReplyEventToMessage`,
`settleRunningToolCalls`, `contextAfterTerminal`, `ensureAssistantMessage`, `emptyMessageFields`;
`chatStore.applyReplyEvent` delegates message transitions to it.

- `reply.reasoning` appends its `delta` to `message.reasoning`.
- `reply.tool` upserts the call by `id` in `message.toolCalls`; a running call gains its final
  status, result and duration from the next snapshot.
- `reply.activity` upserts its changed `entries` by stable ID and `rounds` by number onto
  `message.activity` (creating a version-1 index when absent; never reorders existing entries,
  duplicate IDs are idempotent); a settled message keeps its status/`updatedAt` and a live one
  becomes/remains `streaming`. Empty payloads are no-ops; terminal reply events preserve the
  activity index they carry.
- Terminal reply events locally settle any still-running calls to `failed`/`cancelled`
  (`isError: true` on failed) in the store.
- Terminal `stats` and `contextAfterTerminal` merge `Conversation.context` (occupancy from the
  last assistant message with stats); the terminal payload `stats` is optional.
  `ensureAssistantMessage` covers an event before the snapshot; `emptyMessageFields` keeps
  normalized empty defaults. Event semantics:
  [conversation-contracts.md](../architecture/conversation-contracts.md#chat-ui-contract);
  rendering: [chat.md](../design/chat.md#reply-activity).

## Chat history and snapshot races

- `sendMessage` resolves `false` (refused) before `messagesLoaded` or while the active
  conversation is pending deletion or tombstoned; the composer restores the draft when the send
  is refused. A locked conversation disables the composer and header Stop.
- Flags: `messagesLoaded` distinguishes a loaded (possibly empty) conversation from an
  unloaded/failed one; `historyError` renders an alert + Retry (`retryLoadMessages`);
  `historyFetching` disables Retry and shows "Loading history…" while a fetch is in flight.
- A single snapshot-fetch scheduler allows one authoritative fetch at a time (initial load or
  reconcile) plus one coalesced pending refresh marker; switching conversation invalidates the
  in-flight fetch and may start a new RPC while the invalidated one settles; reconcile waits
  while sending, streaming or a voice turn is active.
- Snapshots never overwrite live-touched messages (`liveMessagesVersion`,
  `mergeSnapshotMessages`); an assistant stream that overlapped a load is marked so its terminal
  event requests a reconcile (the live copy can lack earlier reasoning/tool artifacts). The
  activity index merges by stable ID/number: snapshot order wins, live-only entries/rounds are
  appended, conflicting entries prefer the live copy only when the live message was touched after
  the snapshot fetch began (`mergeActivityIndex`); unknown future index versions pass through the
  merge unchanged and are interpreted only at render time.
- Error banners carry source identity through `bannerError.ts`: a successful history or
  conversation-list reload clears only the history/list banner it recovered from, never a newer
  unrelated error. A `reply.failed` with a `messageId` records a session diagnostic in
  `replyFailures` and shows under that message without a banner; a message-less `reply.failed`
  sets the `reply.generate` banner. Reply diagnostics survive snapshot reconcile and follow mapped
  message ids on exchange moves, and are removed when their conversation is deleted (tombstoned move
  origin handling mirrors failed-send retention).

## Tombstones and deletion

- Deleting a conversation tombstones it: late events and actions are refused, and stale list
  responses cannot resurrect it. An origin auto-deleted by an exchange move is tombstoned on the
  move notification without invoking the delete workflow or shutting down the mic.
- Delete invalidates the conversation's fetch and pending reconcile before `disableMic` on the
  deleted active conversation, then clears the thread. Delete success also removes that
  conversation's session `replyFailures` entries, drafts and failed sends.
- Deleting the active conversation turns the mic off before clearing the thread; deleting a
  pending switch target invalidates that selection and re-guards the active conversation (or
  turns the mic off when none is active).

## Conversation rename

Visible editor, validation copy and focus behaviour: [chat.md](../design/chat.md#conversation-list).

- `chatStore.renameConversation(id, title)` resolves `false` for a deleting/tombstoned or unknown
  conversation and for invalid input (`validateConversationTitle`: trimmed, 1..200 runes); an
  unchanged trimmed title resolves `true` without a call. Backend errors set the chat
  `ErrorBanner` and resolve `false`.
- Success stores a pending `{title, updatedAt}` overlay and applies it optimistically to the
  summary list (title and `updatedAt` set, list re-sorted newest first); the editor closes only
  after the store confirms success. `loadConversations` re-applies pending overlays over list
  responses that predate the rename via `reconcileConversationRenames` and drops an overlay once
  the response carries the new title; deleting or tombstoning a conversation drops its overlay.
- The inline editor lives in `ConversationList` (local state); the delete confirmation dialog
  (`AlertDialog`) leaves the store's delete workflow unchanged and only guards focus: `Cancel` is
  focused, Esc dismisses and focus returns to the delete trigger, confirm closes the dialog while
  the row shows its in-flight state, and after deletion focus moves to the nearest remaining row
  at the same index or `New` unless focus already moved elsewhere.

## Failed-send retention

Failed sends are retained per conversation in `failedSends: Record<string, FailedSend>` with
`{conversationId, text, error, restored?}`; composer drafts live per conversation in session-only
`drafts: Record<string, string>` (isolated by conversation, kept when switching between Chat and
Settings, never persisted). Visible copy and layout:
[chat.md](../design/chat.md#sending-failures-and-retention).

- A non-active, non-tombstoned rejection keeps the trimmed `text` and error without a banner; an
  active rejection drops the optimistic message, sets the banner and restores the trimmed text
  into that conversation's draft only when the draft is still empty (a newer draft is never
  overwritten); a tombstoned conversation is never retained.
- Returning to a conversation with a retained failure restores its text into that conversation's
  draft only when the draft is empty (a non-empty draft is never overwritten; the error still
  shows from the retained record). The record is marked restored so a later empty draft does not
  restore it again, and stays as the inline error until dismiss or resubmit clears it
  (`clearFailedSend`; `sendMessage` also deletes `failedSends[activeConversationId]` at submit).
- A refused send restores text only into its originating conversation's draft while still empty
  and not tombstoned. Deleted and tombstoned conversations never restore drafts or errors: delete
  success clears retention and draft; a delete in flight keeps them so a failed delete can still
  restore; a tombstoned move origin clears its draft; the inline error stays hidden while locked
  (`selectActiveConversationLocked`).

## Voice store guards

Visible guard behaviour (target-row spinner, `aria-busy`, "Switching…") is in
[voice.md](../design/voice.md#mic-onoff-semantics) and [chat.md](../design/chat.md#conversation-list).

- `chatStore` does not import `voiceStore`. `chatVoiceCoordinator.ts` holds the pure guard
  orchestration over a narrow snapshot (`busy`, `micActive`, `conversationId`,
  `desiredConversationId`, `guardConversationTarget`, `disableMic`); `chatVoice.ts` is the single
  binding that reads `voiceStore`.
- `voiceStore` keeps actual `micEnabled`/`conversationId` (`GetVoiceStatus`/`voice.state`)
  separate from logical `micDesired`/`desiredConversationId` (true while the user wants the mic
  on, including while an open is pending); it also holds `playbackMessageId`, `playbackError`
  (failed `stopPlayback`, dismiss only), `pendingIntentDirection` (`enable`/`disable`/null) and
  `statusLoaded`/`loading`. The panel treats `micDesired || micEnabled` as on; a pending disable
  keeps it disabled via `busy`. Pure rules in `stores/voiceLifecycle.ts`:
  `resolveAppliedMicAck` (a `true` ack confirms capture only when no newer state event arrived;
  stale/superseded attempts are ignored; a newer actual state or capture failure wins; a
  different actual conversation reconciles desired to it), `resolveRejectedMicAck`/`_false` ack and
  error (`reconcileDesiredToActual`; supersession is not a failure), `autoDisableClearsDesired`
  (true even with an empty error unless a newer pending enable), `statusResponseDisposition`
  (newer status request supersedes; any lifecycle revision started after the request makes the
  response stale) and `statusSuccessPatch`/`statusErrorPatch` (status carries `conversationId`
  and `playbackMessageId`; status failure sets `available=false`). `interruptionAfterStateEvent`
  clears interruption on idle/listening/capturing/transcribing. `statusError` (failed
  `GetVoiceStatus`) is stored separately from runtime `error` (`voice.state`/mic intent) and
  `playbackError`, so only the status failure offers `Retry`; audio device/monitor/live-volume
  failures live in their own fields/state and never appear as `voice.state` errors.
  `startMicMonitor`/`stopMicMonitor` no longer reset the active `micLevel` (the backend controls
  final zero and source handover). `chatVoiceCoordinator.ts` keeps conversation-target guards.
- Intent sequences come from `nextMicIntentSequence()`: a positive safe high-water persisted in
  `localStorage` `lily.micIntentSequence`, floored by `Date.now() * 1000` so a renderer reload
  still exceeds the backend's last accepted sequence.
- `chatStore.selectConversation` calls `chatVoice.guardConversationTarget(id)` before switching:
  when a guard promise is needed it sets `pendingConversationId`, awaits the guard and commits
  only if this selection is still current and the guard resolved `true`. `guardConversationTarget`
  returns `null` when the switch is already safe, or a promise that waits for/requests the
  authoritative intent ack (Off when mic is desired off, enable/re-target when desired on).
- Startup auto-selection of the first conversation passes `skipVoiceSync: true` (unless a voice
  intent is in flight) so a status-only `micEnabled` does not retarget the mic. Deleting a
  pending target invalidates that selection and re-guards the active conversation (or turns the
  mic off when none is active); deleting the active conversation turns the mic off before
  clearing the thread. `transferConversationTarget(originId, destinationId)` moves a desired-on
  mic from a moved origin to the destination (a newer target or already-changed target is never
  overwritten; it never disables the mic). `chatVoiceCoordinator.test.ts` covers guard skip,
  restore, stray-mic, shutdown and transfer.

## Settings draft and autosave

Visible save states, footer priority and copy: [settings.md](../design/settings.md#auto-save-and-footer).

- Settings edits are debounced 300 ms (`SETTINGS_SAVE_DEBOUNCE_MS` in `settingsStore.ts`; no Save
  button); pending edits flush on leaving the settings screen and on `beforeunload`. The voice
  capability switches (`microphoneEnabled`, `lilyVoiceEnabled`) flush immediately through the same
  serialized queue, and the Chat composer global LLM profile selector takes the same queue path
  with an immediate flush (`queue({defaultModel}, true)`), never a direct backend write.
  Profile create/update/delete and secret set/clear are immediate calls (no
  debounce). After a batch with a successful capability write,
  `applySuccessfulCapabilities(settings, batch, failedWrites)` patches the committed capability
  values into the store even if the following `GetSettings()` refresh fails. Immediate off
  gestures in `VoiceSettingsSection` call `disableMic` (microphone off while voice is available
  and capture is active/desired/pending) or `stopPlayback(playbackMessageId)` (Lily's voice off
  while playback is active) without waiting for the save; a failed save stays visible/retryable in
  the footer.
- Pure helpers `stores/settingsSave.ts` (`runSettingsOperations`, `planAfterFlush`,
  `deriveSaveStatus`, `isRetryAvailable`) are keyed by typed `SETTINGS_FIELD_MAP` (its keys
  derive `SETTINGS_FIELDS`). Saves are serialized batches (one at a time, latest value wins);
  successful writes are never requeued; in-flight edits are protected.
- Statuses: `idle`, `pending`, `saving`, `write-failed`, `refresh-failed`, `saved`. Dismissing the
  error text never implies success: a failed write or post-write reload keeps its non-Saved
  status and Retry availability. The footer `ErrorNotice` is `role="none"` inside the footer's
  `role="status"` region; `saveFailureOperation` maps the status to `settings.save` or
  `settings.refresh`, and after dismissal `saveFailureFallback` keeps "Not saved"/"Could not reload
  settings" with the outline Retry. `retrySave` repeats only the failed fields or the refresh.
- Partial failure retries only the failed fields, with the next edit or by Retry. A failed
  `getSettings()` re-read after successful writes shows the error and Retry repeats only the
  refresh (no writes are resent). Invalid values are not sent.
- Draft and sync: `settingsDraft.ts` (`syncSettingsDraft`, validators, `contextWindowFor`) and
  `useSettingsDraft.ts` wire draft state for `SettingsScreen.tsx`. The form re-syncs from the
  re-read `GetSettings()` after saves without overwriting edits made meanwhile.
  `useSettingsDraft` also tracks an explicit `llmProfileId` user edit (`explicitProfileEdited`) and
  derives `effectiveLlmProfileId` (explicit draft id, else pending composer target, else draft id);
  Model's select, context window, validation and `useDefaultModelController` all use it.
  `validateParamsDraft(draft, contextWindow)` adds `maxTokens <= floor(contextWindow/4)` using
  `DEFAULT_MAX_TOKENS = 2048` when Max tokens is empty (blocks saving). Model and Advanced edits
  go through `useDefaultModelController`/`defaultModelGroup.ts`, which build the complete
  default-model group and one `UpdateDefaultModel` payload; an empty LLM profile is valid.
- **Composer global LLM profile switch**: `settingsStore.profileSwitch`
  (`{pending, target, failedTarget, error}`) is optimistic UI state separate from committed
  settings. `selectLlmProfile(profileId)` starts a switch from `effectiveDefaultModelArgs()`,
  replaces only `llmProfileId` (`withProfileId`: prompt and nullable params preserved, stop array
  copied), and queues the structured default-model update with an immediate flush. The selector
  stays enabled while pending (rapid switches allowed, last wins, `aria-busy`); every request has
  an id and only the latest request settles the visible `profileSwitch` state — an older
  completion/failure cannot roll back a newer choice or show a stale failure. A queued selector
  waiter dropped by a newer batch is superseded/cleared without touching the latest request.
- **Effective default-model args priority**: `effectiveDefaultModelArgs()` resolves `pending` →
  explicitly tracked `inFlight` batch → `failed` default-model retry → unrefreshed successful
  overlay → committed `settings.defaultModel`; pending/in-flight prompt and nullable params are
  preserved, and the args are cloned for each selector write.
- **Target-profile validation**: before queuing, the composer selector reuses
  `validateDefaultModelValues`/`contextWindowFor` to check the target profile's quarter-window
  against the current Max tokens (materialized default 2048 when empty). A conflict is blocked
  before any queuing/param change and shown as an inline dismiss-only `role="alert"` notice
  ("Switching to <label> allows at most N Max tokens … Lower Max tokens in Settings → Advanced
  first."); the validation error is reference-cached to the settings/snapshot/profileSwitch
  objects so it clears automatically when any of them changes, and it does not discard an earlier
  failed-switch retry intent.
- **Selector failure cleanup and rollback**: a failed selector write rolls the visible selection
  back to the committed profile and shows an inline `settings.save` `ErrorNotice` with `Retry`
  (re-attempts the failed profile) and `Dismiss`. Cleanup neutralizes the matching failed and
  queued `pending.defaultModel` edits for the rolled-back target: restores the committed id while
  preserving prompt/params (dropping an edit that equals committed), keeps different explicit
  profile ids and other pending fields, and skips cleanup when a newer selector owns the queued id,
  so later unrelated Settings edits cannot reactivate the rolled-back profile. Other failed fields
  stay in the Settings queue/footer; unrelated batch failures do not appear as selector errors.
- **Successful write with failed refresh**: a successful selector write patches the committed
  selection (`applySuccessfulDefaultModel` updates `llmProfileId`/`systemPrompt` when the
  default-model write succeeded and nothing failed) and records an `unrefreshedDefaultModel`
  overlay used by effective args, selector validation and the next switch. The overlay clears on
  a successful `GetSettings()` refresh or `load`; a refresh-only failure keeps its retry in the
  Settings footer. A later non-selector successful default-model write clears a settled selector
  `failedTarget`/`error` without clearing an active pending switch.
- **Settings integration**: while a composer switch is pending, Settings → Model shows the
  effective pending profile; prompt/param edits made during the pending switch carry the pending
  target. An explicit Settings profile choice (including the previous committed or a third profile)
  sets `explicitProfileEdited`, stays visible, and saves without silent rewrite.
- **Gating**: while `profileSwitch.pending` is true, Chat blocks new text submission (Send
  disabled, Enter ignored, draft preserved, `aria-describedby`/Send title with `Applying the
  selected LLM profile…`) and blocks starting a new mic capture (`Dictate` disabled with the same
  reason). Active capture/Stop, `Stop playback`, Settings actions and already-running turns stay
  usable. An ongoing capture can still produce a voice turn that reads the old backend profile at
  turn start — an accepted race with no backend coordination.
- Tests: `settingsSave.test.ts`, `settingsDraft.test.ts`, `profileSwitch.test.ts` and
  `llmProfileSelector.test.ts`.

## Profile store and forms

- `profilesStore` keeps the snapshot (`profiles`, `engines`, `keyringAvailable`), caches secret
  statuses and reloads after mutations. `EngineProfilesCard` stays mounted while another tab is
  active (`forceMount`, `hidden`) so the inline create form and secret inputs survive tab switches.
  Editing opens a controlled Radix `Dialog` state (`profileDialog.ts`): create success transitions
  to the edit dialog with "Profile saved."; edit save keeps the dialog open with "Profile saved.";
  stale save completions for a closed/other selection are ignored; `syncEditingProfile` updates the
  selected profile only from a settled error-free snapshot and keeps a stale snapshot from
  overwriting the saved selection. Form or secret busy state blocks dialog dismissal (Esc/close)
  and duplicate submits; outside dismissal is prevented; focus is trapped and restored to the Edit
  trigger or `Add profile`. Cancel/Close discards only unsaved form fields; immediate secret Set/
  Clear calls are independent and persisted. Profile errors use `ErrorNotice`: list load/reload and
  the local reload-after-save error in the dialog use `profiles.load` with a reload-only `Retry`
  (never resubmitting the save, without closing the dialog or discarding input); save failures use
  `profiles.save` with no `Retry` button (Save/Create remains); delete/in-use failures use
  `profiles.delete` with no `Retry` (confirmation and profile stay); secret failures use local
  `secret.set`/`secret.clear` notices with `Retry` only while the input/key still allows a
  meaningful repeat. Client/field validation remains inline.
- `profileParams.ts` and `profileSecrets.ts` hold the form logic: derived key name read-only in
  create and edit modes; a missing descriptor keeps existing params with an inline error and
  Save/Create disabled; `buildProfileParams` emits explicit `true`/`false`; schema defaults
  prefill a new profile; an absent stored numeric/integer value stays empty when editing and
  empty fields are omitted from saved params (clearing `context_window` saves without the key —
  "no trimming", [ADR-0014 LLM context budget](../decisions/0014-llm-context-budget.md)); `step`
  only sets the number input attribute (no client step validation). Visible states:
  [settings.md](../design/settings.md#engine-profiles-tab).

## Statistics resource

- `features/chat/statsResource.ts` + `useStatsResource.ts`: a pure latest-request-wins resource
  with its own sequence, stale-response and stale-failure ignore, and `invalidate`. `StatsPanel`
  runs two independent instances (`getDialogueUsage` summary, `getDialogueMessages` Messages
  block), so one failure or stale response never crosses resources; `statsResource.test.ts`
  covers stale-ignore, invalidate and independent instances. Their error states are separate
  `ErrorNotice` operations (`statistics.summary` / `statistics.messages`) with independent local
  `Retry` calls that reload only their own resource. During a retry the notice stays mounted with
  the retained diagnostic and a disabled `Retry` (`Retrying…`, `aria-busy`) until the promise
  settles.
- `uiStore` holds the session-only `statsPanelOpen`, `statsPanelSelection` and `statsPanelWidth`;
  `chatStore` merges `Conversation.context` for the composer context indicator (design:
  [statistics.md](../design/statistics.md#data-lifecycle)).
- Pure `statsFormat.ts`, `statsSeries.ts` and `statsTheme.ts` have no React or store access:
  formatting rounds for display only, storage stays integer micro-USD and milliseconds, and
  unknown values render as `—` or stay hidden, never `0`.

## Journal stream controller

`features/journal/journalStream.ts` exports `JournalStream` and the React binding
`useJournalStream(source)` (`{state, setPaused, retryLoad, retryLive}`). Module constants carry
the limits shown in
[journal.md](../design/journal.md#polling-live-updates-follow-and-pause)
(`JOURNAL_TAIL_MAX_LINES`, `JOURNAL_TAIL_MAX_BYTES`, `JOURNAL_BACKFILL_CHUNK_BYTES`,
`JOURNAL_LIVE_CHUNK_BYTES`, `JOURNAL_POLL_INTERVAL_MS`, `JOURNAL_SNAPSHOT_POLL_INTERVAL_MS`,
`JOURNAL_POLL_MAX_BACKOFF_MS`, `JOURNAL_PAUSE_MAX_LINES`, `JOURNAL_PAUSE_MAX_BYTES`,
`JOURNAL_PARSE_SLICE_LINES`).

- The controller loads the tail, backfills older chunks from offset 0, parses in slices with idle
  yields and runs a single-flight poll, suspended while the window is hidden and resumed
  immediately; error backoff is `min(4000, max(1500, delay*2))`, reset on success; a missing
  current file yields `noFile` with continued polling.
- Rotation on `batch.rotated`, a changed generation or `liveOffset > fileSizeBytes` pushes a
  rotation item, sets `rotating` for 700 ms and resets offset and generation. Pause buffers raw
  lines up to 5000 lines / 512 KiB; overflow drops the buffer; resume reloads the tail on
  overflow or `pausedRotation`, else appends the buffered lines. The previous-log snapshot polls
  every 1500 ms with `maxBytes: 1` and a replacement note.
- `useJournalWindowBounds` persists geometry to `lily.journal.bounds` debounced 300 ms;
  `useVirtualWindow(rowCount, element)` uses `scrollTop`/`clientHeight` plus `ResizeObserver`.

## Errors and diagnostics

- `lib/uiFailure.ts` owns the closed `FailureOperation` set and the English explanation/action copy
  map; unknown or non-own operations fall back to generic wording. `uiFailureFrom(operation, error)`
  and `extractDiagnostic` keep only an original message string (no objects, stacks, causes or
  metadata), reject blank/"Unknown error", and cap at 2048 code points with a truncation suffix.
  Tests assert explanations do not infer causes from diagnostic text.
- `components/common/ErrorNotice.tsx` renders the copy, native `Details`/`<pre>` only for a real
  diagnostic, and caller-owned `Retry` (`Retrying…`, `aria-busy`) / `Dismiss`; default role is
  `alert`, with `role="none"` inside ancestor live regions (footer status, message log, footer).
- Chat banner (`UiFailure | null`) exposes Retry only for `history.load` and `conversation.list`
  reads; mutations, send, cancel and message-less `reply.generate` have none. Retained send errors
  are local (`conversation.send`, dismiss only). Per-reply diagnostics are session-only in
  `replyFailures`; they never cross conversations, follow exchange moves and are removed on delete.
- Voice: `statusError` (`voice.status`) is Retryable; runtime `error` (`voice.runtime`) and
  `playbackError` (`voice.stopPlayback`, "Could not stop Lily's speech." / "Try again from the
  voice controls.") are dismissible only; `stopPlayback` ignores stale failures by attempt counter.
  Audio device/monitor/volume failures stay local to the Audio card with local Retry
  (`audio.devices`, `audio.monitor`, `audio.volume`), and volume failures guard stale attempts.
  Committed `microphoneEnabled` off suppresses the Audio-tab monitor and disables the microphone
  input select/meter (`Microphone is off in Settings → Voice.`) while output controls stay usable.
- Composer global profile switch errors: failed selector writes use the inline `settings.save`
  `ErrorNotice` with `Retry`/`Dismiss` in the composer selector area (never the Settings footer);
  the target quarter-window conflict is a dismiss-only inline `role="alert"`; Settings footer
  keeps its own failed-field/refresh retries.
- Settings footer failure operations come from save status; load uses `settings.load`. Profile
  surfaces use `profiles.load` (reload-only Retry), `profiles.save` and `profiles.delete` (no Retry
  button; form Save/Create or Delete remains), and local `secret.set`/`secret.clear` with Retry
  only while the input key or stored key still permits a meaningful repeat. Journal viewer uses
  `journal.init`, `journal.read`, `journal.level`, `journal.location`; open-location ignores stale
  responses via an attempt counter and clears/invalidates on source change; startup uses `startup`
  with no Retry. Journal log records remain verbatim and are not `UiFailure` text.

## Lifecycle and failure handling

- Subscriptions are removed on unmount; reply events for non-active conversations are ignored;
  terminal voice turns reconcile from `GetConversation`; bound-method errors are surfaced without
  unhandled promise rejections.
- `CodeBlock` and `CopyMessageButton` share `useCopyFeedback` (`features/chat/useCopyFeedback.ts`):
  each copy attempt uses a counter so superseded completions are ignored, a mounted guard skips
  state updates after unmount, and feedback resets after `COPY_FEEDBACK_MS` 1.6 s; the clipboard
  write is `features/chat/clipboard.ts` (`navigator.clipboard` with Wails `Clipboard.SetText`
  fallback). Rendering: [chat.md](../design/chat.md#markdown-replies),
  [chat.md](../design/chat.md#message-thread).
- `mockBackend.setMicIntent` validates a positive safe-integer sequence, returns `false` at or
  below the high-water mark or when superseded, treats an empty conversation ID as Off, rejects an
  unknown conversation and updates the mock voice state and events
  ([frontend.md](frontend.md#backend-selection-and-mock-parity)).

## Verification and pending gates

- Covered by `node:test`: `stores/settingsSave.ts` (incl. immediate capability flush and
  successful-capability patching), `stores/profileSwitch.ts`,
  `features/chat/llmProfileSelector.ts`, `features/settings/settingsDraft.ts` (incl. capability
  defaults/sync), `features/settings/defaultModelGroup.ts`,
  `features/settings/settingsValidation.ts`, `features/settings/profileDialog.ts`,
  `features/chat/statsResource.ts`, `stores/replyEvent.ts`, `stores/messageActivity.ts`,
  `stores/chatMove.ts`, `stores/chatVoiceCoordinator.ts`, `stores/chatDrafts.ts`,
  `stores/backgroundGeneration.ts`, `stores/conversationRename.ts`, `stores/bannerError.ts`,
  `stores/replyFailures.ts`, `stores/voiceLifecycle.ts`,
  `features/voice/voicePanelMode.ts`, `features/chat/activityView.ts`,
  `features/chat/activityModel.ts` (covered through the view, reply-activity and expansion
  suites), `features/chat/activityExpansion.ts`,
  `features/chat/activityEvents.test.ts` (store/reducer/merge integration),
  `features/chat/replyActivity.test.ts`, `lib/uiFailure.ts` (incl. `voice.stopPlayback`),
  `lib/conversationTitle.ts`, `features/journal/journalFormat.ts`.
- Pending: no DOM/React runner or Vitest yet; component-level state behaviour (history scheduler,
  failed-send retention, voice guards in components, profiles store/dialog, ErrorNotice live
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
