# Dialogue Statistics

Status: Current
Scope: statistics presentation — collapsible right panel on the chat screen, layout modes, resize
handle, focus restoration, scope selector, chart-led Overall and profile views, Messages block, chart
honesty, accessibility and mock parity. Ledger attribution and pricing are owned by
[architecture/statistics.md](../architecture/statistics.md); per-reply meta/detail is in
[chat.md](chat.md#per-reply-statistics); shared UX in [ui-ux.md](ui-ux.md).

## Panel model

- Chat screen only: `<aside id="stats-panel" aria-label="Dialogue statistics">` rendered when
  `uiStore.statsPanelOpen`. Lazy-loaded (`React.lazy`) inside `Suspense` with `StatsPanelFallback` (same
  panel classes, spinner + sr-only `Loading statistics…`).
- Header toggle next to `StreamingIndicator` (the chat header carries no voice elements; the Chat
  voice control sits inline in the composer control row, [voice.md](voice.md)) (`aria-label`/`title` "Toggle dialogue
  statistics", `aria-expanded`, `aria-controls="stats-panel"`) opens/closes; the composer control-row context
  ring does the same with `aria-expanded`/`aria-controls`; sticky panel header "Dialogue statistics"
  (`h2`) with close `X` ("Close statistics") and the scope `Select`; scrolling body.
- Collapsed by default on every start; `statsPanelOpen`, `statsPanelSelection`, `statsPanelWidth` are
  session-only in `uiStore` (never `localStorage`). Scope resets to Overall on conversation switch and
  the panel remounts per conversation. Closing returns focus to the header toggle.
- No modal, no separate screen. Nothing is summed across incompatible units (cost in USD is the only
  universal sum); unknown values are hidden, "—", or a muted "not reported" stub — never 0.
- The composer context-occupancy ring toggles the panel (item 40): while closed it opens the panel
  with **Overall** selected, while open a click closes it ([chat.md](chat.md#context-occupancy-ring)).
  The first statistics screen content stays as it is (tokens and breakdown); per-message statistics
  stay hover/focus-revealed only (item 39).
- Recharts and the chart components exist only in the lazy panel chunk.

### Layout modes

Measured on the chat container (`useStatsPanelLayout`: initial `useLayoutEffect` so first paint has the
right mode, then `ResizeObserver`; zero/hidden measurements ignored). `available = container −
STATS_PANEL_MIN_CHAT_WIDTH` (360); bounds: min `STATS_PANEL_MIN_WIDTH` 320, default
`STATS_PANEL_DEFAULT_WIDTH` 360, max `STATS_PANEL_MAX_WIDTH` 640.

| Mode | When | Width and layout |
|---|---|---|
| normal | unmeasured or `available ≥ 320` (container ≥ 680) | `clamp(preferred, 1, min(640, floor(available)))`, min 320; a stored width above the capped max is tightened only while the panel is open (closed panel never rewrites it) |
| shrink | `available` 200–319 (container 560–679) | `min(preferred, floor(available))`; chat keeps 360 px; stored preference untouched |
| overlay | `available < 200` (container < 560) | absolutely positioned below the header over the chat body; chat body `inert`, header stays visible and interactive; width `min(preferred, min(640, containerWidth))`; stored preference untouched |

- With the `w-72` sidebar and the default width the chat column is ≈ 530 px, acceptable because the
  panel is collapsed by default and collapsible. Width is session-only; only normal mode tightens it.
  The panel body enters with `--animate-panel-in`; panel width is never animated. Overlay top = measured
  header height.

### Resize handle

- 6 px strip on the panel's left edge: `role="separator"`, `aria-orientation="vertical"`,
  `aria-label="Resize statistics panel"`, `aria-valuemin`/`aria-valuemax`/`aria-valuenow` (mode-resolved
  bounds), `aria-valuetext="<width> pixels"`, `tabIndex={0}`, `cursor-col-resize`, thin indicator on
  hover/focus/drag, `title="Drag to resize · double-click to reset"`.
- Pointer drag uses pointer capture (drag left widens) and `user-select: none` + `col-resize` on `body`
  until release/cancel/lost capture/unmount. Keyboard: ArrowLeft widens / ArrowRight narrows by 16 px
  (Shift 32 px), Home → min, End → max; double-click resets toward 360 within the mode bounds. Callbacks
  fire only when the clamped width changes.

### Focus restoration

- Profile selection is autofocus-gated (`autoFocusBack` true only on user-initiated selection — scope
  changed to a profile or a profile row clicked — never on back), so resolving a stored selection after
  async load never steals focus.
- User-initiated profile selection focuses "All statistics"; back focuses the scope trigger; closing
  focuses the header toggle only when the close removed the focused control (focus fell to `body`);
  controls that stay mounted (for example the context ring that closed the panel) keep focus. When
  overlay turns on while focus is in the chat body (or on `body`), focus moves to the header toggle.

### Scope selector

`Select` (`aria-label="Statistics scope"`): **Overall** first, then one entry per `ProfileUsage`
snapshot labelled `LLM · openai-main · gpt-4o-mini` / `STT · …` / `TTS · …` / `Decision · …` (deleted or
renamed profiles still appear; a missing selected profile falls back to Overall).

## Charts and palette

- Charts use the copied MIT shadcn Charts component (`ChartContainer`/`ChartConfig`, `ChartTooltip`/`Content`,
  `ChartLegend`) over Recharts: a 52 px radial context ring, single-row stacked share bars (occupancy,
  cost by profile, token composition, time split, outcomes, profile tokens), the per-reply activity
  histogram and the context-growth area sparkline; CSS `MiniBar`s stay for list-row share affordances.
- Colors come from `--chart-1..6` (`:root` light, `.dark` overrides) via `ChartConfig` (`var(--chart-N)`,
  plus `--muted` and `--destructive`); fixed kind mapping LLM 1, STT 2, TTS 3, Decision 4, Tools 5.
  Chart animations are off.
- `ShareSegment.displayValue` keeps clamped bars honest: the occupancy "Used" bar is clamped to the
  window while tooltip/`aria-label` show the actual used count (over-100% case).
- **Chart accessibility**: every Recharts SVG carries `role="img"` + a descriptive `aria-label` directly
  on the SVG (`RadialBarChart`/`AreaChart`/`BarChart`) with `accessibilityLayer={false}` — no
  `role="application"`, no extra chart tab stop, no `aria-hidden` wrapper around the SVG. The ring's
  center label span is `aria-hidden`; semantic legend/stat rows and summary text carry the values. The
  sparkline label covers first/latest, trend, window, plotted count and gaps (`connectNulls={false}`,
  gaps never bridged; a gapped series renders 2 px dots so isolated known points stay visible; caption
  "Plotted X of Y replies with context data; unreported replies are gaps, not bridged." when some are
  unreported).

## Overall view

Only tiles/cards with data render. *Context hero* (when context is known from `chatStore.context` or the
last reply with reported context tokens): 52 px ring, `used / window` tokens, `N% used` (or "Window not
set"), `Cache hit xx.xx%`, caption "Last reply context occupancy"/"Tokens used in the last reply",
Used/Free occupancy bar (used bar clamped, tooltip/label report the real used tokens when over 100%;
ring destructive at ≥ 90%).

- **KPI tiles** (`repeat(auto-fit, minmax(min(140px,100%), 1fr))` so tiles never overflow a narrow
  shrink/overlay panel): Estimated cost (`~$…` or "Not priced" + unpriced note/"from engine profile
  prices"), LLM tokens (`in … · out …`), Decode speed (`N.N tok/s`), Avg TTFT, LLM calls (+ model time).
- **Estimated cost** card: priced total, stacked bar by priced profile, rows with share/USD, unpriced
  calls excluded and noted, footnote "Estimated from prices in Engine profiles (USD). Subscriptions and
  local endpoints may not bill per token.".
- **Tokens (LLM)** card: stacked composition Uncached input / Cached input / Cache write / Output with
  shares and values, reasoning sub-row under Output, cache hit in the header, "Reasoning tokens are
  included in output." (or "Token usage not reported by the provider."/"No token usage recorded.").
- **Time split** card (non-zero kinds only: LLM model, Tools, STT, TTS first audio, Decision).
  **Outcomes** card only when failed/cancelled > 0.
- **Activity** card: histogram of the last 48 replies with stats — `Peak … · Last …`, metric
  availability, kind legend and context sparkline are computed over that visible last-48 window; metric
  toggle Tokens/Cost/Speed shown only for metrics with data (`role="group"` + `aria-pressed`); captions
  "Per-reply <metric> · N replies with stats"/"Last n of N replies with stats" (stats-bearing replies)
  and "Peak … · Last …"; SVG `aria-label` states metric, window, peak, last and not-reported count;
  custom tooltip with `Reply #N` (true assistant-reply ordinal over all assistant replies, stats-less
  included), non-completed status, tokens, cost, decode speed, wall time, profile · model; unknown values
  render a muted stub and add "<metric> not reported" to the legend; kind legend when several kinds.
  *Context across replies* sparkline when ≥ 2 replies in the window reported context tokens; heading
  adds "(last 48)" when truncated; gap caption when some are unreported.
- **Profiles** list: clickable buttons (`aria-pressed`) select the profile view (active row highlighted;
  share mode cost → tokens → calls; value, share bar, detail line; snapshot/deleted profiles still
  listed; falls back to a *Models* list when `profiles` is empty).
- **Tools** card (per-tool from message stats: count, share bar, time, failed; falls back to overall
  Calls/Failed/Time); **Speech to text** / **Text to speech** cards (when present); **Decision model**
  card (Calls, Tokens or "—", Time; footer "Cost included in the total."); **Messages** block last.

## Profile view

"All statistics" back button (`ArrowLeft`) to Overall (focus per Focus restoration); kind glyph + label
and `profile · model` (or "—"); kind-appropriate KPI tiles (Calls/Requests/Phrases with outcome note,
tokens in/out, decode speed, Avg TTFT, Time; audio input/time; characters/audio produced/first-audio
latency; Estimated cost + unpriced note); *Tokens* composition card with cache hit and reasoning
footnote for `llm`/`decision`; unpriced/estimate footnotes; **Messages** block after the cost
footnotes.

## Messages block

A `SectionCard` "Messages" (header count "N message(s)" once loaded) in the Overall view (last, after
the Decision model card) and every profile view. One accordion per message in chronological order;
messages without reply stats and without metered groups are omitted.

- Accordion semantics: `<button>` inside an `<h4>` with `aria-expanded` and `aria-controls` (body id
  from `useId`), chevron `aria-hidden`, collapsed by default; open body is `role="region"` named
  "Message <id> statistics". Header: message id left (mono, truncated, `title` = full id) and local sent
  date-time `YYYY-MM-DD HH:mm:ss` right (`<time dateTime>`, `tabular-nums`, muted).
- Body: message text (assistant text with known TTS sound tags stripped, raw text restored if stripping
  leaves it blank; "No text." when empty; failed/cancelled messages muted), then one section per
  `(kind, profileId, model)` group with a kind glyph + model-ref heading:
  - `llm` — the shared `MessageStatsDetail` (`framed={false}`, heading `h6`) when the message has reply
    stats; otherwise compact rows (Calls, Tokens, Avg TTFT, Time, Estimated cost, unpriced note, "Reply
    detail not recorded.").
  - `stt` — Requests (with outcome note), Audio input, Time, Estimated cost + unpriced note.
  - `tts` — Phrases, Characters, Audio produced, First-audio latency, Time, Estimated cost + unpriced.
  - `decision` — one item per decision call: meta line (`recordId · occurredAt · outcome · duration ·
    tokens · cost · Effective: … · Fallback: …`), parsed summary (Model choice, Confidence vs threshold,
    Probabilities, Refusal, Model, Provider, Response ID; omitted when all absent), and the raw provider
    response pretty-printed in a scrollable `<pre>` (raw fallback when unparseable); "No provider
    response recorded for this call." when none stored. Group totals only when no per-call records.
- Scope: **Overall** shows every group; a **profile view** shows only groups matching the selected
  `(kind, profileId, model)` and reply detail only when the reply's `profileId`/`model` match the
  selected `llm` profile. Records with no message or unknown id appear under **Unattributed calls (N)**
  (count = calls; same per-group accordions, header = kind glyph + model label and outcome counts).
- The accordion list sits in a bounded scrollable sub-panel (`max-h-80`, ~320 px, `overflow-y-auto
  overscroll-contain`, bordered; padding keeps focus rings visible); expanded accordions (incl. decision
  JSON) scroll inside it while card header, loading/error/empty states and Unattributed stay outside.
- States: loading "Loading messages…" (`role="status"`, spinner), error `ErrorNotice`
  (`statistics.messages`, `role="alert"`: explanation + action, optional `Details`, `Retry` calling
  the Messages reload only), empty "No messages with statistics in this scope yet.". During a
  retry the existing notice stays mounted (the previous diagnostic is retained while loading) and
  its `Retry` button is disabled with `Retrying…`, a spinner and `aria-busy` until the reload
  settles; success replaces it with data and failure shows the new diagnostic. The block loads
  independently of the summary, so a message-list failure never hides Overall/profile totals. Open
  state is component-local.

## Data lifecycle

- `getDialogueUsage(conversationId)` and `getDialogueMessages(conversationId)` run as two independent
  `useStatsResource` instances (`features/chat/statsResource.ts`, each with its own request sequence
  guard) on open and when the active conversation changes, with a 500 ms debounced refresh while open on
  terminal `reply.*` events of the active conversation and on `voice.state` transitions to
  `listening`/`idle` (voice calls finished); stale responses are ignored.
- Summary states: loading `Loading statistics…` (`role="status"`, spinner) → error `ErrorNotice`
  (`statistics.summary`, `role="alert"`: explanation + action, optional `Details`, `Retry` reloading
  the summary only) → no conversation `No conversation selected.` → empty `No usage recorded for
  this dialogue yet.` (legacy conversations) → Overall/Profile views. During a summary retry the
  existing notice stays mounted and its `Retry` button is disabled with `Retrying…` and `aria-busy`
  until the reload settles; success shows the view and failure shows the new diagnostic. No manual
  refresh beyond `Retry`.
- Item 61 sharing: summary and Messages block use the same `UiFailure`/`ErrorNotice` wording policy
  as other screens, with separate operations (`statistics.summary`, `statistics.messages`) and
  separate local `Retry` actions over the two independent resources; one block's failure or retry
  never retries or hides the other. Data, charts and honesty rules are unchanged.
- **Chart honesty**: charts are display-only over backend-reported values; tiles/cards without data are
  omitted; unknown values are hidden/"—"/muted "not reported" stub (never 0); unpriced calls are
  excluded from cost and noted; every cost is labelled an estimate; tokens, audio and characters are
  never summed across kinds; unknown-metric bars use a muted stub (never a zero-height claimed value).
- **Live while streaming**: only the existing `StreamingIndicator`; no live token counters or live
  tok/s; the composer context indicator keeps the previous value (dimmed) and the panel shows the last
  completed values. Per-step timeline is P2.
- **Exchange move**: when `create_conversation` moves the exchange, the panel follows the selected
  conversation: the new conversation's summary, Messages block and per-message costs include the
  moved messages' full usage (including pre-move steps and re-attributed records), and its context
  indicator reflects the actual last model request (including any origin history used by the
  turn); the surviving origin keeps its earlier messages and their statistics.

## Accessibility

- Trigger, header toggle, close, profile rows, back button, message accordion headers and activity
  metric toggle are real buttons with visible focus rings; `aria-expanded`/`aria-controls` on the meta
  trigger, header toggle and accordions; profile rows expose `aria-pressed`; the message body region is
  labelled "Message <id> statistics".
- Section headings are real (`h2`, `h3`; Messages block `h4`, groups `h5`, detail `h6`); loading is
  `role="status"`, errors are `ErrorNotice` `role="alert"` with native `Details` for diagnostics;
  numbers are not `aria-live`.
- Chart SVG labels, ring-center hiding and sparkline label: see
  [Charts and palette](#charts-and-palette).
- Resize handle is a focusable `role="separator"`; overlay mode keeps the chat body `inert` and the
  header above (`z-40`), moving focus to the header toggle when overlay turns on while focus was in the
  body/`body`. Focus restoration is under Panel model.

## Browser mock parity

`VITE_BACKEND=mock`: deterministic per-reply stats (`/fail` partial time without usage, `/slow` with a
tool step, `/tags` priced LLM with cache write/reasoning, cancelled replies with measured time), seeded
history with persisted reasoning and tool-call artifacts (completed, failed, truncated, running),
per-conversation derived usage records (LLM + tool + STT + TTS + decision, including an unpriced case)
returned by `getDialogueUsage`, and per-message statistics (`getDialogueMessages`: seeded per-message
groups, live voice attribution of STT/TTS/decision records to messages, a decision call with answer
snapshot + raw response JSON, an unattributed record); cost/aggregation mirrors Go. Failure flags:
`lily.stats.mockSummaryError=1` makes `getDialogueUsage` reject and
`lily.stats.mockMessagesError=1` makes `getDialogueMessages` reject (full mock flag list:
[frontend.md](../standards/frontend.md#backend-selection-and-mock-parity)). Without generated
`usageservice` bindings, `getDialogueUsage` throws the actionable `wails3 generate bindings` error shown
in the panel's error state.

## Limitations and pending gates

- Statistics are per dialogue only (no cross-session dashboard, period totals or conversation-list
  totals — P2); per-step data is stored but there is no step timeline view (P2).
- No live counters or live tok/s while streaming; costs are USD-only estimates from optional profile
  prices (no bundled price table, currency switch or conversion; TTS audio-minute pricing is P2).
- Panel width and selection are session-only; the panel is chat-screen-only and has no full responsive
  redesign beyond the layout modes (see Panel model). With the panel closed only the composer context
  indicator and per-message hover meta show statistics.
- Statistics formatting/chart helpers have no unit tests yet (Vitest planned; `statsResource.ts`,
  `stores/replyEvent.ts` and `lib/uiFailure.ts` are covered by `node:test`).
- Per-message statistics ([ADR-0020 per-message statistics](../decisions/0020-per-message-statistics.md))
  cover metered kinds only (LLM reply stats, STT, TTS, decision; tool records stay in Overall); decision
  response JSON is stored locally, bounded to the provider cap (64 KiB); calls without a known message id
  appear under Unattributed; Messages block open state resets on remount.

## References

- [architecture/statistics.md](../architecture/statistics.md) — attribution, pricing, snapshot semantics
- [ADR-0016 dialogue statistics](../decisions/0016-dialogue-statistics.md),
  [ADR-0020 per-message statistics](../decisions/0020-per-message-statistics.md),
  [ADR-0023 move the active exchange](../decisions/0023-move-exchange-on-create-conversation.md)
- [chat.md](chat.md) — per-reply meta/detail and context-occupancy ring; [ui-ux.md](ui-ux.md) — shared
  visual language; [product-decisions.md](../product-decisions.md) — items 39–40, 61
