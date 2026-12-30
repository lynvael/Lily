# Frontend state and synchronization

Status: Current
Scope: frontend state ownership and synchronization — stores and pure state modules, Wails events,
concurrency, stale-response rejection, history paging/reconciliation, retry and recovery. Boundaries
and bindings: [frontend.md](frontend.md). Visible behaviour: the design documents
([ui-ux](../design/ui-ux.md), [chat](../design/chat.md), [settings](../design/settings.md),
[voice](../design/voice.md), [statistics](../design/statistics.md),
[journal](../design/journal.md)). Validation:
[settings-contracts.md](../architecture/settings-contracts.md); event semantics:
[conversation-contracts.md](../architecture/conversation-contracts.md),
[voice-contracts.md](../architecture/voice-contracts.md),
[statistics.md](../architecture/statistics.md), [journal.md](../architecture/journal.md).
Single-dialogue decisions: [ADR-0028](../decisions/0028-one-lily-one-history.md).

## State ownership

Stores are Zustand slices of feature state (selectors, no business rules); pure modules hold the
testable state math (all listed pure entries are `node:test`-covered; `activityModel` via the
view/reply-activity/expansion suites).

| Store | Owns |
|---|---|
| `chatStore` (`chatStoreCore`) | The dialogue thread window and opaque `olderCursor`/`newerCursor`, `streamingMessageId`, `sending`, `cancelling`, `context`, single session-only `draft`, error banner, session-only `replyFailures`, history loading/fetching/paging/error states, settled reply IDs; delegates to pure chat modules |
| `voiceStore` | Actual vs desired mic state, `pendingIntentDirection`, `playbackMessageId`/`playbackError`, `statusError` vs runtime `error` (only status Retryable), devices, `micLevel`, `monitorError`; rules in `voiceLifecycle.ts` |
| `settingsStore` | Settings DTO, draft, save queue, diagnostic `error`, optimistic composer `profileSwitch` (`pending`/`target`/`failedTarget`/`error`; `selectLlmProfile`, `dismissProfileSwitchError`, `effectiveDefaultModelArgs`); in-flight batch and unrefreshed successful default-model overlay |
| `profilesStore` | Profiles snapshot, cached secret statuses, reload after mutations, list error text |
| `uiStore` | Screen, theme (`lily.theme`), session-only statistics panel state and width |
| `integrationStore` (planned) | Discord integration state |

Pure modules and chat helpers:

- Chat (`stores/`, `features/chat/`): reducer (`replyEvent`), activity index upsert/merge
  (`messageActivity`; entries by stable ID, rounds sorted by number), live/snapshot merging and
  newest-page reconciliation (`chatHistory`: `mergeLiveMessage`, `mergeSnapshotMessages`,
  `mergeReconcileMessages`, `streamingAssistantId`), paginated window bookkeeping (`pageWindow`),
  single draft restore (`chatDraft`), banner ownership (`bannerError`), per-message diagnostics
  (`replyFailures`), activity projection/model/persistent expansion (`activityView`,
  `activityModel`, `activityExpansion`; UTF-8 byte ranges, legacy/unknown fallbacks, tool
  metadata/counters, grouping, measured-only durations, IDs-only expansion with in-memory fallback),
  selector states and conflict validation (`llmProfileSelector`), latest-request-wins resource
  (`statsResource`), usage message paging (`useUsageMessages`).
- Settings (`features/settings/`, `stores/`): `settingsDraft` (defaults, mapping, sync,
  validators), `defaultModelGroup` (Model/Advanced group with nullable per-field `params`, context
  re-validation), `settingsValidation` (params/prompts → Advanced, `ttsVoice` → Voice, Model Max
  tokens cue, empty LLM profile valid), `profileDialog` (create/edit state, stale guards),
  `settingsSave` (queue keyed by `SETTINGS_FIELD_MAP` whose keys derive `SETTINGS_FIELDS`,
  capability patching, failure operation mapping), `profileSwitch` (switch state, effective-args
  priority, cleanup, patching, settled-failure clearing).
- Voice (`features/voice/`, `stores/`): `voicePanelMode` (voice panel state/visibility for Chat
  inline vs Settings; no Chat compact measurement), `voiceLifecycle` (target-free mic ack/reconcile/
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
- Reply events carry no conversation id and there is no `conversation.created`, exchange move or
  target handoff. `chatStore.applyReplyEvent` updates the single thread for any event message id;
  `reply.activity` with no message ID or empty entries/rounds is ignored before state changes.
  Activity events are non-terminal (keep `streamingMessageId` while live), except one arriving
  after the terminal event updates the settled message's activity without reopening generation.
  Live voice reasoning/tool/activity use the same shared `reply.*` handlers as text turns; there is
  no separate voice live event source.
- `reply.started` updates the live optimistic state and triggers an immediate newest-history
  reconcile (`reconcileNow(allowedReplyId)`) so the canonical user/assistant rows (including voice
  turns whose transcript is not added optimistically) replace placeholders while the reply is
  still streaming. A reconcile that overlaps an active send/stream is coalesced (`pendingReconcile`)
  and re-run when the turn settles; stale reconcile responses are ignored by sequence.
- `voice.transcript` updates only voice status/transcripts (`applyVoiceTranscript` in chat store is
  a no-op comment: chat messages come from history reconciliation). A late transcript never adds
  a message.
- `voice.state` drives actual state, `playbackMessageId` and errors; `micEnabled=false` clears
  desired on (auto-off) even with an empty error unless a newer pending enable is in flight; a
  newer state event or capture failure wins over an older mic ack. `voice.micLevel` is an ephemeral
  normalized `[0,1]` sample, never spooled.
- `voice.state`/`voice.transcript`/`voice.interruption` payloads have no conversation id;
  `voiceStore` no longer has desired/actual conversation targets or guard acks.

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
  terminal `stats` merge into the message and update the stored `context` (occupancy from the last
  assistant message with stats; terminal `stats` optional). An event before the snapshot
  synthesizes the assistant message with normalized empty defaults. Semantics:
  [conversation-contracts.md](../architecture/conversation-contracts.md#chat-ui-contract);
  rendering: [chat.md](../design/chat.md#reply-activity).

## History paging and snapshot races

- `sendMessage` resolves `false` before `messagesLoaded`, while `sending`/streaming, or when the
  trimmed text is empty; the composer restores its draft when refused. There is no conversation
  lock/tombstone/delete gating.
- `messagesLoaded` distinguishes loaded (possibly empty) from unloaded/failed; `historyError`
  renders an alert + Retry (`retryLoadHistory`); `historyFetching` disables Retry and shows
  "Loading history…" while a fetch is in flight.
- Initial load/reconcile reads the newest page (`getHistory("", "older", 50)`). `loadOlderHistory`
  and `loadNewerHistory` use the stored opaque cursors with separate sequence guards, loading/error
  states and `pageWindow` (max four page windows; prepending keeps the reading anchor by
  `MessageList`, newer append trims the far front while preserving visible keys). A newest
  reconcile resets the window to one page when it is the only page, or merges the newest page and
  preserves prefix pages up to the cap; stale paging responses are dropped when a newer reconcile
  started.
- Snapshots never overwrite live-touched messages (`liveMessagesVersion`, `mergeSnapshotMessages`);
  an assistant stream overlapping a load is marked so its terminal event requests reconcile (the
  live copy may lack earlier reasoning/tool artifacts). `mergeReconcileMessages` replaces duplicate
  keys, removes optimistic user placeholders, preserves untouched prefix messages on older pages
  and only keeps live-only messages touched after the snapshot began.
- Activity merges by stable ID/number: snapshot order wins, live-only entries/rounds appended,
  conflicting entries prefer live only when the live message was touched after the snapshot fetch
  began (`mergeActivityIndex`); unknown future index versions pass through unchanged and are
  interpreted only at render time.
- Banners carry source identity (`bannerError.ts`): a successful history reload clears only the
  `history`-owned banner, never a newer unrelated error. `reply.failed` with `messageId` records a
  session diagnostic in `replyFailures` and shows under that message without a banner; a
  message-less `reply.failed` sets the `reply.generate` banner. Diagnostics survive reconcile and
  are keyed by message id.

## Failed-send and draft retention

- A single session-only composer `draft` string is kept across Chat/Settings switches and never
  persisted. A send reject removes the optimistic message, sets the `message.send` banner and calls
  `restoreDraft(trimmed)`, which writes only when the current draft is empty (a newer edit is never
  overwritten). There are no per-conversation drafts, retained sends, tombstones or conversation
  deletions to clean up. Dismissing the banner clears only its tracking.

## Voice store guards

Visible behaviour: [voice.md](../design/voice.md#mic-onoff-semantics).

- `voiceStore` separates actual `micEnabled` (`GetVoiceStatus`/`voice.state`) from logical
  `micDesired` (true while the user wants the mic on, including a pending open); there is no
  conversation target. It also owns `playbackMessageId`, `playbackError` (failed `stopPlayback`,
  dismiss only), `pendingIntentDirection` (`enable`/`disable`/null), `statusLoaded`/`loading`.
  Panel on = `micDesired || micEnabled`; a pending disable stays off via `busy`.
- `voiceLifecycle.ts`: a `true` ack confirms capture only if no newer state event arrived; a newer
  actual state or capture failure wins. A stale or superseded `SetMicIntent` returns `false`
  without error (`ErrEnableSuperseded` maps to `false`), never `true`; stale/superseded attempts
  are ignored. A current `false` result is not a failure and reconciles desired to actual; a current
  thrown error surfaces in `error` and reconciles desired to actual. `micEnabled=false`
  auto-disables desired even with an empty error unless a newer pending enable exists; a newer
  status request supersedes older ones and a response is stale when any lifecycle revision started
  after the request; status success carries `playbackMessageId`, failure sets `available=false`;
  interruption clears on idle/listening/capturing/transcribing.
- `statusError` (failed `GetVoiceStatus`) stays separate from runtime `error` (`voice.state`/mic
  intent) and `playbackError`, so only a status failure offers `Retry`; audio device/monitor/
  live-volume failures stay in their own fields/state and never appear in `voice.state`.
  Monitor start/stop never reset active `micLevel` (backend owns final zero and source handover).
- Intent sequences are a positive safe high-water in localStorage `lily.micIntentSequence`,
  floored by `Date.now() * 1000` so a renderer reload exceeds the backend's last accepted
  sequence.
- TTS/playback and microphone state are independent: a mic-off transition never suppresses a
  text reply's playback; `Lily's voice` off stops current playback immediately and future replies
  are silent. A new accepted typed send retires residual playback on the backend.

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
  independent instances (`getUsageSummary` globals, `getUsageMessages` loaded detail paging
  controller `useUsageMessages`), so one failure or stale response never crosses resources. Error
  states are separate `ErrorNotice` operations (`statistics.summary`/`statistics.messages`) with
  independent local `Retry` calls reloading only their own resource; during retry the notice stays
  mounted with the retained diagnostic and a disabled `Retry` (`Retrying…`, `aria-busy`) until the
  promise settles. Paging errors keep separate `olderError`/`newerError` inline notices.
- `uiStore` holds session-only `statsPanelOpen`, `statsPanelSelection` and `statsPanelWidth`;
  `chatStore` keeps `context` from `HistoryPage.context` for the composer context indicator
  (design: [statistics.md](../design/statistics.md#data-lifecycle)).
- `statsFormat.ts`, `statsSeries.ts` and `statsTheme.ts` are pure: formatting rounds for display
  only; storage stays integer micro-USD and milliseconds; unknown values render as `—` or stay
  hidden, never `0`. All-time summary charts use `usage.overall`/`profiles`; loaded-page charts
  (activity, tool shares) derive from the Messages page and are labelled loaded-page, not all-time.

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
- Chat banner (`UiFailure | null`) offers Retry only for the `history.load` read (paging errors
  likewise); mutations, send, cancel and message-less `reply.generate` have none. Retained send
  errors are local (`message.send`, dismiss only; draft restored by the store). Per-reply
  diagnostics are session-only, keyed by message id and removed with reload/remount; they have no
  Retry until item 43. `FAILURE_OPERATIONS` no longer includes `conversation.list` or
  conversation/move operations.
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
  suites under `frontend/tests/` (including `chatStoreVoiceSync`, `pageWindow`, `activityEvents`,
  `activityView`, `activityExpansion`, `replyEvent`, `replyFailures`, `bannerError`, `statsResource`,
  `settingsSave`, `settingsDraft`, `settingsValidation`, `profileDialog`, `profileSwitch`,
  `llmProfileSelector`, `voiceLifecycle`, `voicePanelMode`, `uiFailure`, `journalFormat`). 211
  frontend tests passed on 2026-12-30 along with frontend build/lint and mock smoke (Lynae).
- Pending: no DOM/React runner or Vitest yet; component-level state behaviour is verified by review
  and manual checks — policy in [testing.md](testing.md). Native desktop and a user database remain
  unverified.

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
  [ADR-0026 voice capabilities, playback suppression and conversational metering](../decisions/0026-voice-capabilities-playback-suppression-and-metering.md),
  [ADR-0027 reply activity and provider-independent TTS](../decisions/0027-reply-activity-and-provider-independent-tts.md),
  [ADR-0028 one Lily dialogue](../decisions/0028-one-lily-one-history.md)
