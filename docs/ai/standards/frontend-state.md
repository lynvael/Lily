# Frontend state and synchronization

Status: Current
Scope: frontend state ownership and synchronization — stores and pure state rules, Wails events,
concurrency, stale-response rejection, history paging/reconciliation, retry and recovery.
Boundaries and bindings: [frontend.md](frontend.md). Visible behaviour: the design documents
([ui-ux](../design/ui-ux.md), [chat](../design/chat.md), [settings](../design/settings.md),
[voice](../design/voice.md), [statistics](../design/statistics.md),
[journal](../design/journal.md)). Validation:
[settings-contracts.md](../architecture/settings-contracts.md); event semantics:
[conversation-contracts.md](../architecture/conversation-contracts.md),
[voice-contracts.md](../architecture/voice-contracts.md),
[statistics.md](../architecture/statistics.md), [journal.md](../architecture/journal.md).
Single-dialogue decisions: [ADR-0028](../decisions/0028-one-lily-one-history.md).

## State ownership

Stores are Zustand slices of feature state (selectors, no business rules); pure state modules hold
the testable state math.

| Area | Owns |
|---|---|
| Chat | Thread window and opaque older/newer cursors, active streaming message, sending/cancelling flags, context, single session-only draft, recovered voice text merge and dictation notice, error banner, session-only per-message diagnostics, history loading/fetching/paging/error states, settled reply IDs |
| Voice | Actual vs desired mic state, pending intent direction, continuous draft snapshot/version and frozen countdown total, playback message id/error, status error separate from runtime error (only status retryable), devices, mic level, measured input dBFS and processed/raw source, monitor error |
| Settings | Settings DTO, draft, save queue, diagnostic error, optimistic composer profile switch, in-flight batch and unrefreshed successful default-model overlay |
| Profiles | Profiles snapshot, cached secret statuses, reload after mutations, list error |
| Tools | Committed neutral global switch, fail-closed loading/error, pending/save error, serialized load/save queue |
| MCP | MCP snapshot, loading/error, per-action pending counters, serialized snapshot queue, connection-status polling, post-Tools-save refresh |
| Instructions | Ordered instruction list, loading/error, serialized mutation queue and busy flag |
| UI | Screen, theme (`lily.theme`), session-only statistics panel state and width |
| Integrations | Static OpenCode not-connected/not-available display; no backend state yet (Discord integration state planned) |

Pure rules cover the chat reducer, activity index/expansion, live and snapshot merging, paging
bookkeeping, draft restore, banner ownership, per-message diagnostics, selector validation, usage
paging and latest-request-wins resources, settings defaults/validation/grouping, profile form and
switch state, tools switch state, MCP status/URL/trust-review display, instruction
validation/order, voice lifecycle, statistics formatting, journal parsing, and built-in tool and
integration catalog descriptors.
Storage is limited to the keys in
[frontend.md](frontend.md#module-boundaries-fsd-pages-first); statistics panel state is session-only.

## Wails event synchronization

- Reply and voice subscriptions are app-level (voice events `voice.state`/`voice.transcript`/
  `voice.interruption`/`voice.draft`) through the Wails runtime event API; they run once at app
  level so a reply survives screen switches and are removed on unmount. `voice.draft` snapshots
  and events feed the read-only preview, countdown and recoverable-text recovery; events ignore
  `version <= lastAppliedVersion`, snapshots apply equal or newer versions but never clobber a
  newer event, and the frozen send-pause total is tracked from observed countdowns so settings
  edits do not rescale progress (a mid-draft snapshot falls back until a full countdown is
  observed). `voice.micLevel` is subscribed only
  in the meters through a shared ref-counted hook (Chat dashed, Settings panel, Audio tab
  level and sensitivity controls), never at app level; the first mount resets level, input
  dBFS, source and monitor error and subscribes, the last unmount unsubscribes.
- Reply events carry no conversation id; there is no `conversation.created`, exchange move or
  target handoff. The chat reducer updates the single thread for any event message id;
  `reply.activity` with no message ID or empty entries/rounds is ignored before state changes.
  Activity events are non-terminal (the streaming message id stays live), except one arriving
  after the terminal event updates the settled message's activity without reopening generation.
  Live voice reasoning/tool/activity use the same shared `reply.*` handlers as text turns; there
  is no separate voice live event source.
- `reply.started` updates live optimistic state and triggers an immediate newest-history
  reconcile so canonical user/assistant rows (including voice turns whose transcript is not
  added optimistically) replace placeholders while the reply is streaming. A reconcile that
  overlaps an active send/stream is coalesced and re-run when the turn settles; stale reconcile
  responses are ignored by sequence.
- `voice.transcript` updates only voice status/transcripts; chat messages come from history
  reconciliation. A late transcript never adds a message. When a recoverable draft has zero
  pending fragments, app-level recovery merges its text into the typed draft once per draft
  version (existing typed text preserved; duplicate snapshots/remounts retry only dismissal) and
  calls `DismissVoiceDraft` so the preview clears; the recovered text is never auto-sent and
  the generic dictation notice stays until dismissed.
- `voice.interruption` updates the interruption line; a `silence` decision also requests a
  newest-history reconcile because the committed user-message batch produces no reply event. The
  request obeys the shared pending/coalescing rules (deferred while sending or streaming or while
  a load/reconcile is in flight) and never adds optimistic or transcript messages, changes the
  active turn or bypasses history sequence guards. A failed save emits no `voice.interruption`, so
  no silence reconcile runs.
- `voice.state` drives actual state, `playbackMessageId` and errors; `micEnabled=false` clears
  desired on (auto-off) even with an empty error unless a newer pending enable is in flight; a
  newer state event or capture failure wins over an older mic ack. `voice.micLevel` is ephemeral
  and never spooled; its patch clamps the normalized `[0,1]` level and the optional measured
  `inputDbfs` to `-80..0`, stores the `processed` source when reported, and clears measured input
  and source on a level error or absent fields. Draft readiness and countdown come from
  `VoiceDraft` only, never from `voice.state`; `voice.draft` is ephemeral and never spooled.
- No voice payload carries a conversation id; the voice store has no conversation targets or
  guard acks.

## Reply event reducer

- `reply.reasoning` appends `delta` to `message.reasoning`.
- `reply.tool` upserts by `id` in `message.toolCalls`; a running call gains final status, result
  and duration from the next snapshot.
- `reply.activity` upserts changed `entries` by stable ID and `rounds` by number onto the
  activity index (version-1 index created when absent; existing entries never reordered;
  duplicate IDs idempotent); settled messages keep status/`updatedAt`, live ones become or remain
  `streaming`; empty payloads are no-ops; terminal events preserve the activity index they carry.
- Terminal events settle still-running calls to `failed` (`isError: true`) or `cancelled`;
  terminal stats merge into the message and update stored context (occupancy from the last
  assistant message with stats; terminal stats optional). An event before the snapshot
  synthesizes the assistant message with normalized empty defaults. Semantics:
  [conversation-contracts.md](../architecture/conversation-contracts.md#chat-ui-contract);
  rendering: [chat.md](../design/chat.md#reply-activity).

## History paging and snapshot races

- Sending resolves `false` before messages are loaded, while sending/streaming, or when the
  trimmed text is empty; the composer restores its draft when refused. There is no conversation
  lock/tombstone/delete gating.
- Loaded, unloaded/failed, error alert with Retry, and fetching ("Loading history…", Retry
  disabled) are distinct states.
- Initial load/reconcile reads the newest page (oldest direction, limit 50). Loading older and
  newer history uses stored opaque cursors with separate sequence guards, loading/error states
  and a page window (max four page windows; prepending keeps the reading anchor, newer appends
  trim the far front while preserving visible keys). A newest reconcile resets the window to one
  page when it is the only page, or merges the newest page and preserves prefix pages up to the
  cap; stale paging responses are dropped when a newer reconcile started.
- Snapshots never overwrite live-touched messages; an assistant stream overlapping a load is
  marked so its terminal event requests reconcile (the live copy may lack earlier reasoning/tool
  artifacts). Reconciling replaces duplicate keys, removes optimistic user placeholders, preserves
  untouched prefix messages on older pages and only keeps live-only messages touched after the
  snapshot began.
- Activity merges by stable ID/number: snapshot order wins, live-only entries/rounds are
  appended, conflicting entries prefer live only when the live message was touched after the
  snapshot fetch began; unknown future index versions pass through unchanged and are interpreted
  only at render time.
- Banners carry source identity: a successful history reload clears only the `history`-owned
  banner, never a newer unrelated error. `reply.failed` with a message id records a session
  diagnostic and shows under that message without a banner; a message-less one sets the
  `reply.generate` banner. Diagnostics survive reconcile and are keyed by message id.

## Failed-send and draft retention

A single session-only composer draft string is kept across Chat/Settings switches and never
persisted. A send reject removes the optimistic message, sets the `message.send` banner and
restores the trimmed text into the draft only when the draft is empty (a newer edit is never
overwritten). There are no per-conversation drafts, retained sends, tombstones or conversation
deletions to clean up. Dismissing the banner clears only its tracking.

## Voice store guards

Visible behaviour: [voice.md](../design/voice.md#mic-onoff-semantics).

- The store separates actual `micEnabled` (status/`voice.state`) from logical `micDesired` (true
  while the user wants the mic on, including a pending open); there is no conversation target.
  It also owns `playbackMessageId`, `playbackError` (failed stop playback, dismiss only),
  pending intent direction (enable/disable/null) and status loaded/loading. Panel on =
  `micDesired || micEnabled`; a pending disable stays off.
- A `true` ack confirms capture only if no newer state event arrived; a newer actual state or
  capture failure wins. A stale or superseded `SetMicIntent` returns `false` without error
  (`ErrEnableSuperseded` maps to `false`), never `true`; stale/superseded attempts are ignored. A
  current `false` result is not a failure and reconciles desired to actual; a current thrown
  error surfaces in the runtime error and reconciles desired to actual. `micEnabled=false`
  auto-disables desired even with an empty error unless a newer pending enable exists; a newer
  status request supersedes older ones and a response is stale when any lifecycle revision
  started after the request; status success carries `playbackMessageId`, failure sets
  `available=false`; interruption clears on idle/listening/capturing/transcribing.
- `statusError` (failed status read) stays separate from runtime error (`voice.state`/mic
  intent) and `playbackError`, so only a status failure offers Retry; audio device/monitor/live
  volume failures stay in their own state and never appear in `voice.state`. Monitor start/stop
  never reset active mic level (backend owns final zero and source handover).
- Intent sequences are a positive safe high-water in `localStorage` `lily.micIntentSequence`,
  floored by `Date.now() * 1000` so a renderer reload exceeds the backend's last accepted
  sequence.
- TTS/playback and microphone state are independent: a mic-off transition never suppresses a
  text reply's playback; Lily's voice off stops current playback immediately and future replies
  are silent. A new accepted typed send retires residual playback on the backend.

## Settings draft and autosave

Visible save states, footer priority and copy:
[settings.md](../design/settings.md#auto-save-and-footer).

- Edits debounce 300 ms (no Save button) and flush on leaving Settings or unload. Voice
  capability switches (`microphoneEnabled`, `lilyVoiceEnabled`) and the composer LLM profile
  selector flush immediately through the same serialized queue (the selector queues the default
  model with immediate flush), never a direct backend write; profile create/update/delete and
  secret set/clear are immediate. After a batch with a successful capability write, committed
  capability values are patched even if the following settings refresh fails. `micSensitivityDb`
  (integer `-80..0` dBFS, default `-50`) saves through the debounced batch; Go validates the
  range. `fragmentSilenceMs`/`sendSilenceMs` (integer `1..10000`/`1..60000`, defaults
  `200`/`2500`, send ≥ fragment) are validated as a pair before queuing (invalid pairs queue
  nothing; both-change saves order the enabling update and flush so Go's cross-field checks
  pass). Immediate off
  gestures disable capture (when voice is available and capture is active/desired/pending) or
  stop playback (when Lily's voice is off during playback) in the Voice settings without waiting
  for the save; a failed save stays visible and retryable in the footer.
- Saves are serialized batches (one at a time, latest value wins); successful writes are never
  requeued; in-flight edits are protected.
- Statuses: idle, pending, saving, write-failed, refresh-failed, saved. Dismissing error text
  never implies success: a failed write or post-write reload keeps a non-Saved status and Retry.
  The footer error notice is `role="none"` inside the footer status region; failures map to
  `settings.save`/`settings.refresh`, and after dismissal the footer keeps its fallback text
  with the outline Retry. Retry repeats only failed fields or the refresh; the next edit also
  retries failed fields. A failed settings re-read after successful writes offers refresh-only
  Retry (no writes resent). Invalid values are not sent.
- The draft re-syncs from re-read settings without overwriting edits made meanwhile; explicit
  profile id edits override the pending composer target in the effective profile (explicit draft
  id → pending target → draft id), used by the Model select, context window, validation and the
  default-model controller. Advanced params must satisfy `maxTokens <= floor(contextWindow/4)`
  with materialized default 2048 when empty (blocks saving). Model and Advanced edits build one
  complete default-model group and one grouped update payload; an empty LLM profile is valid.
- **Composer global LLM profile switch:** switch state is optimistic UI state separate from
  committed settings. Starting a switch from effective args replaces only the profile id (prompt
  and nullable params preserved, stop array copied) and queues the default-model update with an
  immediate flush. The selector stays enabled while pending (rapid switches, last wins,
  `aria-busy`); every request has an id and only the latest settles visible state — an older
  completion/failure cannot roll back a newer choice or show a stale failure. A queued selector
  waiter dropped by a newer batch is superseded/cleared without touching the latest request.
- **Effective default-model args priority:** pending → explicitly tracked in-flight batch →
  failed default-model retry → unrefreshed successful overlay → committed default model;
  pending/in-flight prompt and nullable params are preserved; args are cloned per selector write.
- **Target-profile validation:** before queuing, the selector checks the target profile's
  quarter-window against current Max tokens (materialized default 2048 when empty). A conflict
  blocks before queuing or param change and shows an inline dismiss-only `role="alert"` naming
  the limit and "Lower Max tokens in Settings → Advanced first."; the error is reference-cached
  to settings/snapshot/switch objects so it clears when any changes, and it does not discard an
  earlier failed-switch retry intent.
- **Selector failure cleanup and rollback:** a failed selector write rolls visible selection back
  to the committed profile and shows an inline `settings.save` `ErrorNotice` with Retry
  (re-attempts the failed profile) and Dismiss. Cleanup neutralizes matching failed/queued
  default-model edits for the rolled-back target: restores the committed id while preserving
  prompt/params (drops an edit equal to committed), keeps different explicit profile ids and
  other pending fields, and skips cleanup when a newer selector owns the queued id so later
  unrelated Settings edits cannot reactivate the rolled-back profile. Other failed fields stay in
  the Settings queue/footer; unrelated batch failures never appear as selector errors.
- **Successful write with failed refresh:** a successful selector write patches the committed
  selection (when the default-model write succeeded and nothing failed) and records an
  unrefreshed default-model overlay used by effective args, selector validation and the next
  switch. The overlay clears on a successful settings refresh or load; a refresh-only failure
  keeps its retry in the Settings footer. A later non-selector successful default-model write
  clears a settled selector failure without clearing an active pending switch.
- **Settings integration:** during a pending switch, Settings → Model shows the effective pending
  profile and prompt/param edits carry the pending target. An explicit Settings profile choice
  (previous committed or a third profile) is tracked as explicit, stays visible and saves without
  silent rewrite.
- **Gating:** while a profile switch is pending, Chat blocks new text submission (Send disabled,
  Enter ignored, draft preserved, described and titled with the applying-profile reason) and new
  mic capture (Dictate disabled with the same reason); active capture/Stop, Stop playback,
  Settings actions and running turns stay usable. An ongoing capture can still read the old
  backend profile at turn start — accepted race, no backend coordination.

## Profile store and forms

- The profiles store keeps the snapshot (profiles, engines, keyring availability), caches secret
  statuses and reloads after mutations. The Engine profiles card stays mounted on other tabs so
  inline create and secret inputs survive tab switches. Editing opens a controlled Radix dialog:
  create success transitions to the edit dialog with "Profile saved."; edit save stays open with
  "Profile saved."; stale save completions for a closed or other selection are ignored; selected
  profile sync updates only from a settled error-free snapshot and prevents a stale snapshot from
  overwriting the saved selection. Form or secret busy state blocks dismissal (Esc/close) and
  duplicate submits; outside dismissal is prevented; focus is trapped and restored to the Edit
  trigger or Add profile. Cancel/Close discards only unsaved fields; immediate secret Set/Clear
  are independent and persisted. Error surfaces: [Errors and diagnostics](#errors-and-diagnostics);
  visible states: [settings.md](../design/settings.md#engine-profiles-tab).
- Form logic: derived key name read-only in create and edit; a missing descriptor keeps existing
  params with an inline error and disables Save/Create; saving emits explicit `true`/`false`
  booleans; schema defaults prefill a new profile; an absent stored numeric/integer value stays
  empty when editing and empty fields are omitted from saved params (clearing the context window
  saves without the key — "no trimming",
  [ADR-0014](../decisions/0014-llm-context-budget.md)); numeric step only sets the input
  attribute (no client step validation).

## Tools, MCP and instruction stores

- The tools store owns the neutral global switch independently of the MCP store: the committed
  bool is `null` until a successful load (fail closed; toggling before load rejects),
  loading/error and pending/save error are separate, and load/refresh/save share one serialized
  queue so a stale load cannot overwrite a newer commit. Toggle stores the backend's committed
  bool; a failed save keeps the previous committed value and shows a dismissible `tools.toggle`
  notice. A successful Tools save triggers a separate MCP snapshot refresh through the MCP queue;
  refresh failure is tracked as an MCP error and never fails or reverts the Tools save.
- The MCP store holds the last snapshot, loading/error, per-action pending counters and a
  single serialized queue for all snapshot-returning backend calls, so a slower poll or action
  response cannot overwrite newer state. Polling runs only while a server reports `connecting`
  and no load error is shown. Trust confirmation is UI-enabled only for an untrusted, not yet
  trusted server whose displayed current fingerprint matches the fingerprint the user reviewed;
  a fingerprint change resets review. Displayed URLs strip query, fragment and credentials and
  display text collapses control characters/whitespace. Pending keys are per action and target,
  so one pending switch does not disable unrelated controls.
- The instructions store keeps the ordered list, loading/error, a busy flag and one serialized
  mutation queue. Create, update, delete, enable toggle and move all save immediately (no 300 ms
  settings draft); move computes the adjacent permutation from the current visible list and
  rejects boundaries or missing IDs before calling the backend. Mutations are disabled while any
  mutation is pending; successful responses replace the list, failures leave the last list and
  surface through the operation-specific notice.
- The settings footer does not own Tools, MCP or instruction failures:
  [settings.md](../design/settings.md#tools-tab),
  [settings.md](../design/settings.md#mcp-tab) and
  [Errors and diagnostics](#errors-and-diagnostics) define their local notices.

## Statistics resource

- Latest-request-wins resource with its own sequence, stale-response/stale-failure ignore and
  invalidation. The statistics panel runs two independent instances (global summary and loaded
  message detail paging), so one failure or stale response never crosses resources. Error states
  are separate `ErrorNotice` operations (`statistics.summary`/`statistics.messages`) with
  independent local Retry calls reloading only their own resource; during retry the notice stays
  mounted with the retained diagnostic and a disabled Retry ("Retrying…", `aria-busy`) until the
  promise settles. Paging errors keep separate older/newer inline notices.
- UI state holds session-only panel open, selection and width; chat keeps context from the
  history page for the composer context indicator (design:
  [statistics.md](../design/statistics.md#data-lifecycle)).
- Statistics formatting and series remain display-only: storage stays integer micro-USD and
  milliseconds; unknown values render as `—` or stay hidden, never `0`. All-time summary charts
  use the global summary; loaded-page charts (activity, tool shares) derive from the Messages page
  and are labelled loaded-page, not all-time.

## Journal stream controller

- Loads the tail, backfills older chunks from offset 0, parses in slices with idle yields and
  runs a single-flight poll, suspended while hidden and resumed immediately; error backoff is
  `min(4000, max(1500, delay*2))`, reset on success; a missing current file yields the no-file
  state with continued polling. Limits and visible behaviour:
  [journal.md](../design/journal.md#polling-live-updates-follow-and-pause).
- Rotation on a rotated batch, a changed generation or live offset beyond file size pushes a
  rotation item, sets rotating for 700 ms and resets offset and generation. Pause buffers raw
  lines up to 5000 lines / 512 KiB; overflow drops the buffer; resume reloads the tail on overflow
  or paused rotation, else appends the buffered lines. The previous-log snapshot polls every
  1500 ms with a 1-byte lookahead and a replacement note.
- Window bounds persist to `lily.journal.bounds` debounced 300 ms; the virtual window uses
  scroll offset and client height plus a resize observer.

## Errors and diagnostics

Shared error policy (closed failure-operation set, English explanation/action copy, bounded
diagnostic extraction, `ErrorNotice`):
[frontend.md](frontend.md#security-and-frontend-rules). State-specific retry and announcement
rules:

- Diagnostics reject blank/"Unknown error" and keep only an original message string capped at
  2048 code points; tests assert explanations never infer causes from diagnostic text.
  `ErrorNotice` defaults to `role="alert"`, uses `role="none"` inside ancestor live regions
  (footer status, message log), and shows "Retrying…"/`aria-busy` while a Retry is pending.
- Chat banner offers Retry only for the `history.load` read (paging errors likewise); mutations,
  send, cancel and message-less `reply.generate` have none. Retained send errors are local
  (`message.send`, dismiss only; draft restored by the store). Per-reply diagnostics are
  session-only, keyed by message id and removed with reload/remount; they have no Retry until item
  43. No conversation-list or conversation/move operation exists.
- Voice: status failure (`voice.status`) is retryable; runtime error (`voice.runtime`) and
  playback error (`voice.stopPlayback`, "Could not stop Lily's speech." / "Try again from the
  voice controls.") are dismiss-only, with stop playback ignoring stale failures by attempt
  counter. Audio device/monitor/volume failures stay local to the Audio card with local Retry
  (`audio.devices`/`audio.monitor`/`audio.volume`); volume failures guard stale attempts.
  Committed `microphoneEnabled` off suppresses the Audio-tab monitor and disables the microphone
  select/meter (`Microphone is off in Settings → Voice.`); output controls stay usable.
- Failed composer selector writes show inline `settings.save` `ErrorNotice` with Retry/Dismiss in
  the selector area (never the Settings footer); a quarter-window conflict is a dismiss-only
  inline `role="alert"`; the Settings footer keeps its own retries.
- Settings footer failure operations come from save status (Retry repeats only failed fields or
  the refresh); load uses `settings.load`. Profile surfaces: `profiles.load` has reload-only Retry
  (including the local reload-after-save error in the edit dialog, never resubmitting the save,
  keeping dialog and input); `profiles.save`/`profiles.delete` have no Retry button (Save/Create
  or Delete remains; a delete/in-use failure keeps confirmation and profile);
  `secret.set`/`secret.clear` Retry only while the input key or stored key permits a meaningful
  repeat; client validation stays inline. Tools: `tools.load` Retry reloads the committed tools
  switch only; `tools.toggle` is a dismissible local notice without automatic retry, with the
  switch remaining available. MCP: `mcp.load` Retry reloads the snapshot only;
  `mcp.reload` covers load-config/revocation problems and manual reload; `mcp.trust`,
  `mcp.reconnect`, `mcp.toggle` and `mcp.tool` are dismissible local notices without automatic
  retry, with the action remaining available. Instructions: `instructions.load` Retry reloads
  the list only; `instructions.save`/`instructions.delete`/`instructions.reorder` are local
  notices (editing a field clears save errors), with mutation controls remaining for repeat.
  Journal: `journal.init`, `journal.read`, `journal.level`,
  `journal.location`; open-location ignores stale responses via an attempt counter and
  clears/invalidates on source change; startup uses `startup` with no Retry. Journal log records
  stay verbatim and are not `UiFailure` text.

## Verification and pending gates

- Pure state rules are covered by the frontend Node test suite: chat, activity, paging, reply
  failures, banner ownership, statistics resources, settings save/draft/validation/profile
  dialog/profile switch/selector (including dictation pauses), tools switch state, MCP
  status/display/trust-review, instruction validation/order, voice lifecycle, draft version and
  countdown guards, recovered-text merge/dismissal, error copy and journal parsing.
- Pending: no DOM/React runner or Vitest yet; component-level state behaviour is verified by
  review and manual checks — policy in [testing.md](testing.md). Native desktop and a user
  database remain unverified.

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
  [ADR-0029 MCP tools and system instructions](../decisions/0029-mcp-tools-and-system-instructions.md),
  [ADR-0017 journal window and JSONL log](../decisions/0017-journal-window-and-jsonl-log.md),
  [ADR-0020 per-message statistics](../decisions/0020-per-message-statistics.md),
  [ADR-0022 lively chat rendering](../decisions/0022-lively-chat-rendering.md),
  [ADR-0026 voice capabilities, playback suppression and conversational metering](../decisions/0026-voice-capabilities-playback-suppression-and-metering.md),
  [ADR-0027 reply activity and provider-independent TTS](../decisions/0027-reply-activity-and-provider-independent-tts.md),
  [ADR-0028 one Lily dialogue](../decisions/0028-one-lily-one-history.md),
  [ADR-0032 pages-first strict FSD](../decisions/0032-frontend-fsd-pages-first.md),
  [ADR-0038 manual microphone sensitivity](../decisions/0038-manual-microphone-sensitivity.md),
  [ADR-0039 continuous voice draft](../decisions/0039-continuous-voice-draft.md)
