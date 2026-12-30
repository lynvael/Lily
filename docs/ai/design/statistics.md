# Dialogue Statistics

Status: Current
Scope: statistics presentation — collapsible right panel on chat, layout modes, resize, focus,
scope selector, chart-led Overall and profile views, all-time vs loaded-page honesty, paged
Messages block, accessibility and mock parity. Attribution, pricing and snapshot semantics:
[architecture/statistics.md](../architecture/statistics.md); per-reply meta/detail:
[chat.md](chat.md#per-reply-statistics); shared UX: [ui-ux.md](ui-ux.md). Single-dialogue global
usage: [ADR-0028](../decisions/0028-one-lily-one-history.md).

## Panel model

- Chat screen only: an `<aside id="stats-panel" aria-label="Dialogue statistics">` when open, a
  lazy chunk with a styled fallback (spinner + sr-only loading text). The header toggle next to
  the streaming indicator and the composer context ring toggle it. Header "Dialogue statistics"
  with close and the scope selector; scrolling body.
- Collapsed by default on every start; open state, selection and width are session-only. Scope
  resets to Overall when the panel remounts; there is no conversation switch. Closing returns
  focus to the header toggle.
- No modal or separate screen. Nothing is summed across incompatible units (USD cost is the only
  universal sum); unknown values are hidden, "—" or a muted "not reported" stub — never 0.
- The composer context ring opens with **Overall** selected; while open it closes the panel
  ([chat.md](chat.md#context-occupancy-ring)). Per-message statistics stay hover/focus-revealed
  only in chat (item 39). Charts live only in the lazy panel chunk.
- **Data model boundary**: the global all-time summary has one entry per `(kind, profileId,
  model)` snapshot, including all-time unattributed calls. Per-message usage is one bounded page
  (50 messages, newest first, opaque older/newer cursors; loaded window capped at four frontend
  pages). Charts and breakdowns derived from the loaded usage page are labelled "Loaded usage
  page"/"loaded replies" and never claim all-time totals; all-time cards/tiles come from the
  global summary.

### Layout modes

Measured on the chat container (hidden/zero measurements ignored). `available = container − 360`;
bounds min 320, default 360, max 640.

| Mode | When | Width and layout |
|---|---|---|
| normal | unmeasured or `available ≥ 320` (container ≥ 680) | `clamp(preferred, 1, min(640, floor(available)))`, min 320; a stored width above the capped max tightens only while open (closed never rewrites it) |
| shrink | `available` 200–319 (container 560–679) | `min(preferred, floor(available))`; chat keeps 360 px; stored preference untouched |
| overlay | `available < 200` (container < 560) | over the chat body below the header; chat body `inert`, header visible and interactive; width `min(preferred, min(640, containerWidth))`; stored preference untouched |

- With the `w-72` sidebar the default chat column is ≈ 530 px, acceptable because the panel is
  collapsed by default and collapsible. Width is session-only; only normal mode tightens it. The
  body enters with the panel-in animation; panel width never animates. Overlay top = measured
  header height.

### Resize handle

- 6 px left-edge separator (`role="separator"`, vertical orientation, labelled "Resize
  statistics panel") with mode-bounds value attributes, pixel value text, focusable, thin
  hover/focus/drag indicator and double-click reset. Drag left widens and disables text selection
  until release/cancel; arrow keys resize by 16 px (Shift 32 px), Home/End go to min/max,
  double-click resets toward 360 within mode bounds; callbacks fire only when the clamped width
  changes.

### Focus restoration

- Profile-selection autofocus runs only on user-initiated selection (scope changed to a profile
  or profile row clicked), never on back, so resolving a stored selection after async load never
  steals focus. Profile selection focuses "All statistics"; back focuses the scope trigger;
  closing focuses the header toggle only when close removed the focused control (a mounted
  control such as the context ring keeps focus). When overlay turns on while focus is in the chat
  body or on `body`, focus moves to the header toggle.

### Scope selector

`Select` ("Statistics scope"): **Overall** first, then one entry per profile snapshot labelled
`LLM · openai-main · gpt-4o-mini` / `STT · …` / `TTS · …` / `Decision · …` (deleted or renamed
profiles still appear; a missing selection falls back to Overall).

## Charts and palette

- Copied MIT shadcn Charts over Recharts: radial context ring, single-row stacked share bars
  (occupancy, cost by profile, token composition, time split, outcomes, profile tokens),
  per-reply activity histogram and context-growth area sparkline; CSS mini-bars stay for list-row
  share affordances.
- Light/dark chart tokens `--chart-1..6` plus muted/destructive; fixed kind mapping LLM 1, STT 2,
  TTS 3, Decision 4, Tools 5. Animations off.
- Clamped bars stay honest: the occupancy "Used" bar is clamped to the window while tooltip and
  accessible label show the actual used count (over-100% case).
- **Chart honesty**: every all-time summary/card/tile comes from the global summary; charts and
  breakdowns built from the loaded Messages page are labelled loaded-page with explicit "not
  all-time" wording (activity bars, context sparkline, tool shares, message rows). Global
  all-time tool totals sit beside the loaded tool breakdown; no chart silently mixes windows.
- **Chart accessibility**: every chart SVG carries `role="img"` and a descriptive `aria-label`
  directly on the SVG with the accessibility layer off — no `role="application"`, no extra tab
  stop, no `aria-hidden` wrapper. The ring's center label is `aria-hidden`; legend/stat rows and
  summary text carry the values. The sparkline label covers first/latest, trend, window, plotted
  count and gaps; gaps are never bridged, isolated known points stay visible as small dots, and
  a caption notes plotted versus total replies when some are unreported.

## Overall view

Only tiles/cards with data render. Opening note states that totals are all-time while activity,
tool breakdown and message details use the loaded usage page. Context hero (when known from chat
or the last reply with reported context tokens): radial ring with used/window tokens, percent
used (or "Window not set"), cache hit percentage, last-reply occupancy caption, Used/Free bar
with the used bar clamped and real tokens in tooltip/label; ring destructive at ≥ 90%.

- **KPI tiles** (auto-fit grid of ≥ 140 px tiles so they never overflow narrow panels): estimated
  cost (`~$…` or "Not priced" + unpriced note), LLM tokens, decode speed, average TTFT, LLM
  calls (+ model time).
- **Estimated cost** card: priced total, stacked bar by priced profile, rows with share/USD,
  unpriced calls excluded and noted, footnote that prices come from Engine profiles in USD and
  subscriptions or local endpoints may not bill per token.
- **Tokens (LLM)** card: stacked uncached input / cached input / cache write / output with shares
  and values, reasoning sub-row under output, cache hit in header, and a reasoning-included or
  usage-not-reported/no-usage note.
- **Time split** card (non-zero kinds only: LLM model, tools, STT, TTS first audio, decision);
  **Outcomes** card only when failed/cancelled > 0.
- **Activity** card (loaded usage page only): histogram of the last 48 loaded replies with stats
  — peak/last, metric availability, kind legend and context sparkline over that window; metric
  toggle tokens/cost/speed only for metrics with data (`role="group"` + `aria-pressed`); captions
  name the metric and loaded-reply scope. Tooltip shows true assistant-reply ordinal (stats-less
  included), non-completed status, tokens, cost, decode speed, wall time, profile · model;
  unknown values render a muted stub and add a not-reported legend entry. Sparkline when ≥ 2
  replies reported context tokens; heading notes the 48-reply cap when truncated; gap caption
  when some are unreported; footnote states the chart is based on the loaded usage messages page,
  not all-time totals, which appear in the summary cards above.
- **Profiles** list (all-time): clickable rows (`aria-pressed`) select the profile view (active
  row highlighted; share mode cost → tokens → calls; value, share bar, detail line; snapshot or
  deleted profiles still listed; falls back to a Models list when profiles are empty).
- **Tools** card: all-time header (`All-time: N calls · time`) plus loaded-page per-tool rows
  (count, share bar, time, failed; footnote that shares are within loaded tool calls and are not
  all-time totals, with all-time totals shown above); falls back to all-time calls/failed/time
  when no loaded rows.
- **Speech to text** / **Text to speech** cards (when present, all-time); **Decision model** card
  (all-time calls, tokens or "—", time; footnote that cost is included in the total); **Messages**
  block last.

## Profile view

"All statistics" back button to Overall (focus per Focus restoration); kind glyph + label and
`profile · model` (or "—"); kind-appropriate KPI tiles from the global summary (calls/requests/
phrases with outcome note, tokens, decode speed, TTFT, time; audio input/time; characters/audio
produced/first-audio latency; estimated cost + unpriced note); *Tokens* composition card with
cache hit and reasoning footnote for `llm`/`decision`; unpriced/estimate footnotes; **Messages**
block after the cost footnotes.

## Messages block

A "Messages" section card (header action "Loaded page · N message(s)" once loaded) in Overall
(last, after the Decision model card) and every profile view. It shows one bounded usage-detail
page (50 messages, newest first; window up to four pages) from the paged usage service; load-older
and load-newer buttons appear while their cursor exists with separate loading/error states. Each
message is one accordion in chronological order; messages without reply stats and without metered
groups are omitted.

- Accordion button in an `h4` with `aria-expanded`/`aria-controls`, hidden chevron, collapsed by
  default; open body is a named `role="region"`. Header shows message id (monospace, truncated,
  full id in title) and local sent date-time.
- Body: message text (assistant text with known TTS sound tags stripped, raw restored if blank, a
  no-text stub when empty; failed/cancelled muted), then one section per `(kind, profileId,
  model)` group with a kind glyph and model-ref heading:
  - `llm` — the shared reply detail with headings suppressed one level, or compact rows (calls,
    tokens, TTFT, time, estimated cost, unpriced note, "Reply detail not recorded.").
  - `stt` — requests with outcome note, audio input, time, estimated cost + unpriced note.
  - `tts` — phrases, characters, audio produced, first-audio latency, time, cost + unpriced.
  - `decision` — per call: meta line (record id, time, outcome, duration, tokens, cost,
    effective/fallback), parsed summary (model choice, confidence vs threshold, probabilities,
    refusal, model, provider, response id; omitted when absent), raw provider response
    pretty-printed in a scrollable block (raw fallback when unparseable); a note when none is
    stored. Group totals only when no per-call records.
- Scope: **Overall** shows every group; a **profile view** shows only matching
  `(kind, profileId, model)` groups and reply detail only when the reply's `profileId`/`model`
  match the selected `llm` profile. Records with no message or unknown id appear under **All-time
  unattributed calls (N)** from the global summary (count = calls; same accordions), not from the
  loaded page.
- The list sits in a bounded scrollable sub-panel (~320 px, internal scroll with overscroll
  containment, bordered; padding keeps focus rings visible); expanded accordions scroll inside
  it while card header, paging, loading/error/empty states and unattributed records stay outside.
  Open state is component-local.
- States: loading message (status spinner), `statistics.messages` `ErrorNotice` (optional
  `Details`, Retry reloading Messages only), empty message. The block loads independently, so a
  message-list failure never hides totals.

## Data lifecycle

- Global summary and paged message detail run as two independent latest-request-wins resources
  (own sequence guards) on open, with a 500 ms debounced refresh while open on terminal `reply.*`
  events and on `voice.state` transitions to `listening`/`idle`; stale responses are ignored
  ([frontend-state.md](../standards/frontend-state.md#statistics-resource)).
- Summary states: loading status spinner → `statistics.summary` `ErrorNotice` (optional `Details`,
  Retry reloading summary only) → empty "No usage recorded yet." → Overall/Profile views. No
  manual refresh beyond Retry.
- Item 61: summary and Messages share the failure policy with separate operations and Retry
  actions; one block's failure or retry never retries or hides the other. During any retry the
  existing notice stays mounted (previous diagnostic retained while loading) with Retry disabled
  (`Retrying…`, spinner or `aria-busy`) until settled; success shows data, failure the new
  diagnostic.
- **Chart honesty**: charts are display-only over backend values; tiles/cards without data are
  omitted; unknown values are hidden/"—"/muted "not reported" stub (never 0); unpriced calls are
  excluded from cost and noted; every cost is labelled an estimate; tokens, audio and characters
  are never summed across kinds; unknown-metric bars use a muted stub (never a claimed zero);
  loaded-page series and tool shares never present themselves as all-time.
- **Live while streaming**: only the existing streaming indicator; no live token counters or live
  tok/s; the composer context indicator keeps the previous value (dimmed) and the panel shows the
  last completed values. Per-step timeline is P2.
- **No exchange move**: usage is global across the one dialogue; there is no per-conversation
  summary, move-time re-attribution or conversation switch. Refresh keeps the loaded page context
  and all-time summary current.

## Accessibility

- Trigger, header toggle, close, profile rows, back, message accordions, paging buttons and
  metric toggle are real buttons with visible focus rings; `aria-expanded`/`aria-controls` on the
  meta trigger, header toggle and accordions; profile rows expose `aria-pressed`; message body
  region is named with the message id. Real headings (`h2`, `h3`; Messages block `h4`, groups
  `h5`, detail `h6`); loading `role="status"`; errors `ErrorNotice` `role="alert"` with native
  `Details`; numbers not `aria-live`. Chart labels: [Charts and palette](#charts-and-palette).
  Resize handle focusable as a separator; overlay keeps the chat body `inert` and the header
  above, moving focus to the header toggle when focus was in the body. Shared baseline:
  [ui-ux.md](ui-ux.md#accessibility-baseline).

## Browser mock parity

Mock mode provides deterministic per-reply stats (partial time without usage for failure,
tool-step timing for slow, priced LLM with cache write/reasoning, cancelled replies with measured
time), a seeded one-dialogue history with persisted reasoning/tool-call artifacts paging past one
page, a global all-time summary derived from seeded usage, and paged per-message statistics
(seeded groups, live voice attribution of STT/TTS/decision records, a decision call with answer
snapshot + raw response JSON, an unattributed record); cost and aggregation mirror Go. Failure
flags: [frontend.md](../standards/frontend.md#backend-selection-and-mock-parity). Without
generated usage bindings the calls throw the actionable `wails3 generate bindings` error.

## Limitations and pending gates

- Global all-time summary plus bounded loaded detail only (no period/date breakdowns or
  cross-dialogue dashboard; per-step data is stored but there is no step timeline view — P2).
- No live counters or live tok/s while streaming; costs are USD-only estimates from optional
  profile prices (no bundled price table, currency switch or conversion; TTS audio-minute pricing
  is P2). Retention, clear and export are undecided; the ledger and dialogue grow unbounded until
  then.
- Panel width and selection are session-only; chat-screen-only with no full responsive redesign
  beyond the layout modes. With the panel closed only the composer context indicator and
  per-message hover meta show statistics.
- Statistics formatting/chart helpers have no component tests yet; pure-module logic is covered by
  the frontend Node suite (Vitest planned, [testing.md](../standards/testing.md)).
- Per-message statistics ([ADR-0020 per-message statistics](../decisions/0020-per-message-statistics.md))
  cover metered kinds only (replies with stats, LLM, STT, TTS, decision; tool records stay in
  Overall/loaded tool breakdown); decision response JSON is stored locally, bounded to the
  provider cap (64 KiB); calls without a known message id appear under All-time unattributed
  calls; Messages block open state resets on remount; the loaded Messages window is capped at
  four pages.

## References

- [architecture/statistics.md](../architecture/statistics.md) — attribution, pricing, snapshot semantics
- [ADR-0016 dialogue statistics](../decisions/0016-dialogue-statistics.md),
  [ADR-0020 per-message statistics](../decisions/0020-per-message-statistics.md),
  [ADR-0028 one Lily dialogue](../decisions/0028-one-lily-one-history.md)
- [chat.md](chat.md) — per-reply meta/detail and context-occupancy ring; [ui-ux.md](ui-ux.md) —
  shared visual language; [product-decisions.md](../product-decisions.md) — items 39–40, 61, 66
