# Dialogue Statistics

Status: Current
Scope: statistics presentation — collapsible right panel on chat, layout modes, resize, focus,
scope selector, chart-led Overall and profile views, global all-time vs loaded-page honesty,
paged Messages block, accessibility and mock parity. Attribution and pricing:
[architecture/statistics.md](../architecture/statistics.md); per-reply meta/detail:
[chat.md](chat.md#per-reply-statistics); shared UX: [ui-ux.md](ui-ux.md). Single-dialogue global
usage: [ADR-0028](../decisions/0028-one-lily-one-history.md).

## Panel model

- Chat screen only: `<aside id="stats-panel" aria-label="Dialogue statistics">` when open; lazy
  chunk with a same-styled fallback (spinner + sr-only `Loading statistics…`). The header toggle next
  to `StreamingIndicator` ("Toggle dialogue statistics", `aria-expanded`,
  `aria-controls="stats-panel"`) and the composer context ring toggle it; sticky header "Dialogue
  statistics" (`h2`) with close `X` ("Close statistics") and the scope `Select`; scrolling body.
- Collapsed by default on every start; open state, selection and width are session-only. Scope
  resets to Overall when the panel remounts; there is no conversation switch to reset for.
  Closing returns focus to the header toggle.
- No modal or separate screen. Nothing is summed across incompatible units (USD cost is the only
  universal sum); unknown values are hidden, "—", or a muted "not reported" stub — never 0.
- The composer context ring opens the panel with **Overall** selected; while open it closes it
  ([chat.md](chat.md#context-occupancy-ring)). Per-message statistics stay hover/focus-revealed only
  (item 39). Recharts and chart components live only in the lazy chunk.
- **Data model boundary**: `GetUsageSummary` is the global all-time summary (`Overall`, one entry
  per `(kind, profileId, model)` snapshot, all-time unattributed calls); `GetUsageMessages` returns
  one bounded page of per-message usage detail (50 messages per page, newest page first, opaque
  `olderCursor`/`newerCursor`; loaded window capped at four frontend pages). Charts and per-tool /
  per-message breakdowns derived from the loaded usage page are explicitly labelled "Loaded usage
  page"/"loaded replies" and never claim all-time totals; all-time cards/tiles come from the global
  summary.

### Layout modes

Measured on the chat container (hidden/zero measurements ignored). `available = container − 360`;
bounds min 320, default 360, max 640.

| Mode | When | Width and layout |
|---|---|---|
| normal | unmeasured or `available ≥ 320` (container ≥ 680) | `clamp(preferred, 1, min(640, floor(available)))`, min 320; a stored width above the capped max tightens only while open (closed never rewrites it) |
| shrink | `available` 200–319 (container 560–679) | `min(preferred, floor(available))`; chat keeps 360 px; stored preference untouched |
| overlay | `available < 200` (container < 560) | over the chat body below the header; chat body `inert`, header visible and interactive; width `min(preferred, min(640, containerWidth))`; stored preference untouched |

- With the `w-72` sidebar and default width the chat column is ≈ 530 px, acceptable because the panel
  is collapsed by default and collapsible. Width is session-only; only normal mode tightens it. The
  body enters with `--animate-panel-in`; panel width never animates. Overlay top = measured header
  height.

### Resize handle

- 6 px left-edge strip: `role="separator"`, `aria-orientation="vertical"`, `aria-label="Resize
  statistics panel"`, `aria-valuemin`/`aria-valuemax`/`aria-valuenow` (mode bounds),
  `aria-valuetext="<width> pixels"`, focusable, thin hover/focus/drag indicator,
  `title="Drag to resize · double-click to reset"`. Drag left widens and disables text selection
  until release/cancel/lost capture/unmount. ArrowLeft/ArrowRight resize by 16 px (Shift 32 px),
  Home/End go to min/max, double-click resets toward 360 within mode bounds; callbacks fire only
  when the clamped width changes.

### Focus restoration

- Profile-selection autofocus runs only on user-initiated selection (scope changed to a profile or
  profile row clicked), never on back, so resolving a stored selection after async load never steals
  focus. Profile selection focuses "All statistics"; back focuses the scope trigger; closing focuses
  the header toggle only when close removed the focused control (a mounted control such as the
  context ring keeps focus). When overlay turns on while focus is in the chat body or on `body`,
  focus moves to the header toggle.

### Scope selector

`Select` (`aria-label="Statistics scope"`): **Overall** first, then one entry per profile snapshot
labelled `LLM · openai-main · gpt-4o-mini` / `STT · …` / `TTS · …` / `Decision · …` (deleted or
renamed profiles still appear; a missing selection falls back to Overall).

## Charts and palette

- Charts use copied MIT shadcn Charts over Recharts: 52 px radial context ring, single-row stacked
  share bars (occupancy, cost by profile, token composition, time split, outcomes, profile tokens),
  per-reply activity histogram and context-growth area sparkline; CSS `MiniBar`s stay for list-row
  share affordances.
- Colors via `--chart-1..6` (light/dark) plus `--muted`/`--destructive`; fixed kind mapping LLM 1,
  STT 2, TTS 3, Decision 4, Tools 5. Animations off.
- Clamped bars stay honest: the occupancy "Used" bar is clamped to the window while tooltip and
  `aria-label` show the actual used count (over-100% case).
- **Chart honesty**: every all-time summary/card/tile comes from `GetUsageSummary`; charts and
  breakdowns built from the loaded Messages page are labelled as loaded-page data with explicit
  "not all-time" wording (activity bars, context sparkline, tool breakdown shares, message rows).
  The global all-time tool totals sit beside the loaded tool breakdown; no chart silently mixes
  windows.
- **Chart accessibility**: every chart SVG carries `role="img"` + a descriptive `aria-label` directly
  on the SVG with the accessibility layer off — no `role="application"`, no extra tab stop, no
  `aria-hidden` wrapper. The ring's center label is `aria-hidden`; legend/stat rows and summary text
  carry the values. The sparkline label covers first/latest, trend, window, plotted count and gaps
  (gaps never bridged; 2 px dots keep isolated known points visible; caption "Plotted X of Y replies
  with context data; unreported replies are gaps, not bridged." when some are unreported).

## Overall view

Only tiles/cards with data render. Opening note: "All-time totals for the whole dialogue. Activity,
tool breakdown and message details below use the loaded usage page." *Context hero* (when context
is known from the chat store or the last reply with reported context tokens): 52 px ring, `used /
window` tokens, `N% used` (or "Window not set"), `Cache hit xx.xx%`, caption "Last reply context
occupancy"/"Tokens used in the last reply", Used/Free occupancy bar (used bar clamped,
tooltip/label report real used tokens when over 100%; ring destructive at ≥ 90%).

- **KPI tiles** (auto-fit grid of ≥ 140 px tiles so they never overflow narrow panels): Estimated
  cost (`~$…` or "Not priced" + unpriced note/"from engine profile prices"), LLM tokens
  (`in … · out …`), Decode speed (`N.N tok/s`), Avg TTFT, LLM calls (+ model time).
- **Estimated cost** card: priced total, stacked bar by priced profile, rows with share/USD, unpriced
  calls excluded and noted, footnote "Estimated from prices in Engine profiles (USD). Subscriptions
  and local endpoints may not bill per token.".
- **Tokens (LLM)** card: stacked Uncached input / Cached input / Cache write / Output with shares and
  values, reasoning sub-row under Output, cache hit in header, "Reasoning tokens are included in
  output." (or "Token usage not reported by the provider."/"No token usage recorded.").
- **Time split** card (non-zero kinds only: LLM model, Tools, STT, TTS first audio, Decision);
  **Outcomes** card only when failed/cancelled > 0.
- **Activity** card (loaded usage page only): histogram of the last 48 loaded replies with stats —
  `Peak … · Last …`, metric availability, kind legend and context sparkline over that window; metric
  toggle Tokens/Cost/Speed only for metrics with data (`role="group"` + `aria-pressed`); captions
  "Per-reply <metric> · N loaded replies with stats"/"Last n of N loaded replies with stats" and
  "Peak … · Last …"; SVG `aria-label` states metric, loaded-page scope, peak, last and not-reported
  count; tooltip with `Reply #N` (true assistant-reply ordinal over loaded assistant replies,
  stats-less included), non-completed status, tokens, cost, decode speed, wall time, profile ·
  model; unknown values render a muted stub and add "<metric> not reported" to the legend. *Context
  across loaded replies* sparkline when ≥ 2 replies in the window reported context tokens; heading
  adds "(last 48)" when truncated; gap caption when some are unreported; footnote "Based on the
  loaded usage messages page — not all-time totals. Global all-time totals are shown in the summary
  cards above."
- **Profiles** list (all-time): clickable buttons (`aria-pressed`) select the profile view (active
  row highlighted; share mode cost → tokens → calls; value, share bar, detail line; snapshot/deleted
  profiles still listed; falls back to a *Models* list when profiles is empty).
- **Tools** card: all-time header (`All-time: N calls · time`) plus loaded-page per-tool rows
  (count, share bar, time, failed; footnote "Tool breakdown is based on the loaded usage messages
  page — not all-time totals. Shares are within loaded tool calls; all-time totals are shown
  above."); falls back to all-time overall Calls/Failed/Time when no loaded rows.
- **Speech to text** / **Text to speech** cards (when present, all-time); **Decision model** card
  (all-time Calls, Tokens or "—", Time; footer "Cost included in the total."); **Messages** block
  last.

## Profile view

"All statistics" back button (`ArrowLeft`) to Overall (focus per Focus restoration); kind glyph +
label and `profile · model` (or "—"); kind-appropriate KPI tiles from the global summary
(Calls/Requests/Phrases with outcome note, tokens in/out, decode speed, Avg TTFT, Time; audio
input/time; characters/audio produced/first-audio latency; Estimated cost + unpriced note);
*Tokens* composition card with cache hit and reasoning footnote for `llm`/`decision`; unpriced/
estimate footnotes; **Messages** block (loaded page) after the cost footnotes.

## Messages block

A `SectionCard` "Messages" (header action "Loaded page · N message(s)" once loaded) in Overall
(last, after the Decision model card) and every profile view. It shows one bounded usage-detail
page (50 messages per page, newest page first; page window up to four pages via `pageWindow`),
fetched from `GetUsageMessages(cursor, direction, limit)`; `Load older messages` / `Load newer
messages` buttons appear while their cursor exists with separate loading/error states. Each message
is one accordion in chronological order; messages without reply stats and without metered groups
are omitted.

- Accordion: button in an `<h4>` with `aria-expanded` and `aria-controls`, chevron `aria-hidden`,
  collapsed by default; open body is `role="region"` named "Message <id> statistics". Header:
  message id left (mono, truncated, `title` = full id) and local sent date-time `YYYY-MM-DD HH:mm:ss`
  right (`<time dateTime>`, `tabular-nums`, muted).
- Body: message text (assistant text with known TTS sound tags stripped, raw restored if blank; "No
  text." when empty; failed/cancelled muted), then one section per `(kind, profileId, model)` group
  with a kind glyph + model-ref heading:
  - `llm` — the shared reply detail with headings suppressed one level to fit, or compact rows
    (Calls, Tokens, Avg TTFT, Time, Estimated cost, unpriced note, "Reply detail not recorded.").
  - `stt` — Requests (with outcome note), Audio input, Time, Estimated cost + unpriced note.
  - `tts` — Phrases, Characters, Audio produced, First-audio latency, Time, Estimated cost + unpriced.
  - `decision` — one item per call: meta line (`recordId · occurredAt · outcome · duration · tokens ·
    cost · Effective: … · Fallback: …`), parsed summary (Model choice, Confidence vs threshold,
    Probabilities, Refusal, Model, Provider, Response ID; omitted when all absent), and raw provider
    response pretty-printed in a scrollable `<pre>` (raw fallback when unparseable); "No provider
    response recorded for this call." when none stored. Group totals only when no per-call records.
- Scope: **Overall** shows every group; a **profile view** shows only matching
  `(kind, profileId, model)` groups and reply detail only when the reply's `profileId`/`model` match
  the selected `llm` profile. Records with no message or unknown id appear under **All-time
  unattributed calls (N)** from the global summary (count = calls; same accordions, header = kind
  glyph + model label and outcome counts), not from the loaded page.
- The list sits in a bounded scrollable sub-panel (`max-h-80`, ~320 px, `overflow-y-auto`
  overscroll-contain, bordered; padding keeps focus rings visible); expanded accordions scroll
  inside it while card header, paging, loading/error/empty states and Unattributed stay outside.
  Open state is component-local.
- States: loading "Loading messages…" (`role="status"`, spinner), error `ErrorNotice`
  (`statistics.messages`, `role="alert"`: explanation + action, optional `Details`, `Retry` reloading
  Messages only), empty "No messages with statistics in this scope yet.". Retry behaviour is shared
  with the summary below; the block loads independently, so a message-list failure never hides
  totals.

## Data lifecycle

- `getUsageSummary` (global all-time) and `getUsageMessages` (paged loaded detail) run as two
  independent latest-request-wins resources (own sequence guards) on open, with a 500 ms debounced
  refresh while open on terminal `reply.*` events and on `voice.state` transitions to
  `listening`/`idle`; stale responses are ignored
  ([frontend-state.md](../standards/frontend-state.md#statistics-resource)).
- Summary states: loading `Loading statistics…` (`role="status"`, spinner) → error `ErrorNotice`
  (`statistics.summary`, `role="alert"`: explanation + action, optional `Details`, `Retry` reloading
  summary only) → empty `No usage recorded yet.` → Overall/Profile views. No manual refresh beyond
  `Retry`.
- Item 61: summary and Messages block share the `UiFailure`/`ErrorNotice` policy with separate
  operations (`statistics.summary`, `statistics.messages`) and `Retry` actions; one block's failure or
  retry never retries or hides the other. During any retry the existing notice stays mounted
  (previous diagnostic retained while loading) with `Retry` disabled (`Retrying…`, spinner or
  `aria-busy`) until settled; success shows data, failure the new diagnostic.
- **Chart honesty**: charts are display-only over backend values; tiles/cards without data are
  omitted; unknown values are hidden/"—"/muted "not reported" stub (never 0); unpriced calls are
  excluded from cost and noted; every cost is labelled an estimate; tokens, audio and characters are
  never summed across kinds; unknown-metric bars use a muted stub (never a claimed zero). Loaded-page
  series/tool shares never present themselves as all-time.
- **Live while streaming**: only the existing `StreamingIndicator`; no live token counters or live
  tok/s; the composer context indicator keeps the previous value (dimmed) and the panel shows the
  last completed values. Per-step timeline is P2.
- **No exchange move**: usage is global across the one dialogue; there is no per-conversation
  summary, move-time re-attribution or conversation switch. Refresh keeps the loaded page context
  and all-time summary current.

## Accessibility

- Trigger, header toggle, close, profile rows, back, message accordions, paging buttons and activity
  metric toggle are real buttons with visible focus rings; `aria-expanded`/`aria-controls` on meta
  trigger, header toggle and accordions; profile rows expose `aria-pressed`; message body region is
  labelled "Message <id> statistics". Real headings (`h2`, `h3`; Messages block `h4`, groups `h5`,
  detail `h6`); loading `role="status"`, errors `ErrorNotice` `role="alert"` with native `Details`;
  numbers not `aria-live`. Chart labels: [Charts and palette](#charts-and-palette). Resize handle
  focusable `role="separator"`; overlay keeps the chat body `inert` and header above, moving focus
  to the header toggle when focus was in the body. Shared baseline:
  [ui-ux.md](ui-ux.md#accessibility-baseline).

## Browser mock parity

`VITE_BACKEND=mock`: deterministic per-reply stats (`/fail` partial time without usage, `/slow` with a
tool step, `/tags` priced LLM with cache write/reasoning, cancelled replies with measured time),
seeded one-dialogue history with persisted reasoning/tool-call artifacts (completed, failed,
truncated, running) and paging past one page, global all-time derived usage summary returned by
`getUsageSummary`, and paged per-message statistics (`getUsageMessages`: seeded groups, live voice
attribution of STT/TTS/decision records, a decision call with answer snapshot + raw response JSON,
an unattributed record); cost/aggregation mirrors Go. Failure flags:
`lily.stats.mockSummaryError=1` and `lily.stats.mockMessagesError=1` make the corresponding reader
reject (full flag list:
[frontend.md](../standards/frontend.md#backend-selection-and-mock-parity)). Without generated
`usageservice` bindings, `getUsageSummary`/`getUsageMessages` throw the actionable
`wails3 generate bindings` error.

## Limitations and pending gates

- Global all-time summary plus bounded loaded detail only (no period/date breakdowns or
  cross-dialogue dashboard; per-step data is stored but there is no step timeline view — P2).
- No live counters or live tok/s while streaming; costs are USD-only estimates from optional profile
  prices (no bundled price table, currency switch or conversion; TTS audio-minute pricing is P2).
  Retention, clear and export are undecided; the ledger and dialogue grow unbounded until then.
- Panel width and selection are session-only; chat-screen-only with no full responsive redesign
  beyond the layout modes. With the panel closed only the composer context indicator and per-message
  hover meta show statistics.
- Statistics formatting/chart helpers have no unit tests yet (Vitest planned; `statsResource.ts`,
  `stores/replyEvent.ts` and `lib/uiFailure.ts` are covered by `node:test`); frontend pure-module
  tests ran 211 cases on 2026-12-30.
- Per-message statistics ([ADR-0020 per-message statistics](../decisions/0020-per-message-statistics.md))
  cover metered kinds only (replies with stats, LLM, STT, TTS, decision; tool records stay in
  Overall/loaded tool breakdown); decision response JSON is stored locally, bounded to the provider
  cap (64 KiB); calls without a known message id appear under All-time unattributed calls; Messages
  block open state resets on remount; the loaded Messages window is capped at four pages.

## References

- [architecture/statistics.md](../architecture/statistics.md) — attribution, pricing, snapshot semantics
- [ADR-0016 dialogue statistics](../decisions/0016-dialogue-statistics.md),
  [ADR-0020 per-message statistics](../decisions/0020-per-message-statistics.md),
  [ADR-0028 one Lily dialogue](../decisions/0028-one-lily-one-history.md)
- [chat.md](chat.md) — per-reply meta/detail and context-occupancy ring; [ui-ux.md](ui-ux.md) — shared
  visual language; [product-decisions.md](../product-decisions.md) — items 39–40, 61, 66
