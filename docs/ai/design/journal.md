# Journal Window

Status: Current
Scope: Journal log-viewer window — window model, layout, states, keyboard, accessibility, polling,
follow/pause and mock scenarios. Logging, redaction, rotation and read guarantees:
[architecture/journal.md](../architecture/journal.md); shared UX: [ui-ux.md](ui-ux.md); module
contract: [frontend.md](../standards/frontend.md#journal-window-implemented).

## Window model and entry

- A named Wails window `"journal"` (title "Journal — Lily", URL `/journal.html`, second Vite
  entry), opened idempotently: an open window is restored and focused; closing destroys it; a
  later open creates a new one. It is a **separate window**, not a main-app screen.
- Default 1040×720, minimum 640×420, clamped to the primary work area (centered unless saved
  bounds carry a position). Bounds persist in `localStorage` `lily.journal.bounds`, written by the
  window (300 ms debounce on resize/focus/blur, flushed on unload) and read by the main window
  before opening.
- **Entry points**: the main sidebar `Journal` item below a divider and global `Ctrl+Shift+L`
  (ignores key repeat; no Alt/Meta). Closing the main window quits Lily even with the Journal
  open; closing the Journal does not quit. Theme follows `lily.theme` (`dark` unless `"light"`),
  applied before mount and synced via the `storage` event; no toggle here. No new Wails events;
  the Journal polls.

## Layout

1. **Header**: heading "Journal" and size line `X of Y` against the 25 MiB cap (with ` — rotates
   soon` at ≥ 95%), log path (monospace, middle-truncated, full path in `title`), `Log file`
   select (`Current log (lily.log)` / `Previous log (lily.log.1)`, previous disabled without a
   backup), `Copy` (visible raw records; disabled at 0) and `Open file location`, plus an inline
   copy notice (`role="status"`/`role="alert"`). Below: a local `journal.location` `ErrorNotice`
   with optional `Details` and `Retry` for the current source; each attempt increments a counter
   and only the latest applies; switching source clears the error and invalidates in-flight
   attempts.
2. **Controls**: **Recording level** (Debug/Info/Warn/Error; per-level help states the level and
   above are written to `lily.log` and stderr; disabled and explained when not editable; inline
   status; `journal.level` failure with `Retry`/`Retrying…`). **Show** (`All levels (Debug)`,
   `Info and above`, `Warn and above`, `Error only`; hint names the active level). **Search**
   (search input, placeholder "Search records…", "Search log records", clear `X`;
   case-insensitive substring over the raw line). **Live** (`Pause`/`Resume` and
   `Following`/`Follow tail` as changing-label actions without `aria-pressed`; disabled in
   snapshot mode with title "Not available for a saved log").
3. **List**: virtualized `role="listbox"` ("Log records"); fixed 28 px rows, 10-row overscan and
   spacers keep the DOM bounded while the whole file (≤ 25 MiB) lives in memory. A floating
   "↓ N new record(s)" button appears bottom-right when following is off and new lines arrived.
4. **Detail** (`role="region"` "Selected record", max 45% height, internal scroll): header with
   local `YYYY-MM-DD HH:MM:SS.mmm` (or `—` for raw lines), level chip (`—` raw), message or raw
   line, and `Copy record` (pretty JSON), `Copy raw line` and `Close record`; body is a scrollable
   pre-wrapped monospace `<pre>`. Records show pretty JSON including `time`/`level`/`msg`/`source`.
5. **Footer**: one polite `role="status"` region (no `aria-atomic`) with `·`-separated status
   segments and a trailing level-status segment; `Back to current log` (snapshot) sits **outside**
   the region after a separator. A live-stopped error shows a local `journal.read` `ErrorNotice`
   (optional `Details`, `Retry` for the live retry) beside a count span, outside the region; the
   list stays usable. Counts debounce 500 ms.

## Row anatomy and level chips

- Selectable row (28 px, monospace, selected accent, hover muted, inset `focus-visible` ring):
  local clock `HH:MM:SS.mmm` (muted, tabular), level chip (`DEBUG`/`INFO`/`WARN`/`ERROR`, or `—`
  for raw), truncated message — `msg` plus muted `key=value` attributes for records, raw text for
  raw lines. Error rows carry a destructive left border.
- Chips are **solid** (opaque, independent of row background): debug/raw neutral, info secondary,
  warn on the warning tokens, error on the destructive tokens (light/dark).
- Non-selectable **day separators** (`role="presentation" aria-hidden="true"`, `── YYYY-MM-DD ──`)
  appear only when shown records span more than one local date. A non-selectable **rotation
  divider** (`role="presentation"` wrapper inside the listbox DOM with the text and a native
  `View previous log` button) reads `Log rotated at HH:MM:SS — earlier records are in the previous
  log`; the button switches the source select to the previous log. Lines load in 400-line slices
  with idle yields so large tails do not block input.

## Recording level vs Show

- `Recording level` changes what Lily **records** (`lily.log` JSON Lines and stderr; persisted in
  `config.json` `logLevel`; live; disabled and explained when `LILY_LOG_LEVEL` comes from `.env`
  or the process environment).
- `Show` only filters displayed lines (default `All levels (Debug)`); raw/legacy lines have no
  level and pass only `All levels`. Changing either never rewrites the log file; there is no
  clear/truncate control (rotation is the only lifecycle).

## States

| State | UI |
|---|---|
| Journal loading / unavailable | full-window status spinner `Loading journal…`; unavailable shows heading `Journal unavailable` + `journal.init` `ErrorNotice` (optional `Details`, `Retry`) + `The main Lily window is still usable.` |
| Loading log (tail read) | list status spinner + `Loading log…`; backfill continues silently |
| No log file yet | `No log file yet — records appear here as Lily writes them.` + path; polling flips to the list when the file appears |
| Empty log file (0 bytes) | `The log file is empty — Lily writes records to this file as it runs.` |
| Torn line (bytes, no complete line yet) | `The log file has no complete lines yet — records appear here once a line finishes writing.` |
| Read error (tail/backfill, not missing file) | `journal.read` `ErrorNotice` (`role="alert"`, optional `Details`, `Retry`; initial focus goes to Retry when no row is selectable) |
| No matches | `No records match the current filters.` + `Reset filters` (clears search, Show = All levels) |
| Live stopped (poll error) | footer `journal.read` `ErrorNotice` + `Retry` beside `N shown of M records`, outside the status region; list usable; backoff in Polling |
| Paused | `Paused — N new records`; `Paused — new records exceed the buffer; resume to reload` on overflow; `Paused — log rotated; resume to reload`; `Resume` reloads on overflow/rotation, else appends buffered lines |
| Snapshot (previous log) | `Snapshot · Previous log (lily.log.1) · N records` + `Back to current log` outside the region; totals from previous log; replaced backup reloads with `Previous log was replaced by a newer rotation.` |
| Rotating | rotation divider inserted; footer `Log file is rotating…` for 700 ms |
| Live following / scrolled up | `● Live` + `Following` + `N shown of M records`; scrolled-up shows `● Live · Not following` and the floating new-records button |
| Level saving / saved | select disabled; `Saving…` beside it and in the footer; `Saved` flash (2 s) both places + "Applies to records written from now on." after a live save; info refreshed |
| Env-locked level | select disabled; help `Controlled by the LILY_LOG_LEVEL environment variable.` |
| Level not live (mock/legacy) | note `Saved — applies from the next start (currently recording X).`; also shown initially when info reports a restart requirement while editable |
| Level save error / locked race | select re-enabled on current level; `journal.level` `ErrorNotice` (optional `Details`, `Retry`, `Retrying…`); running level unchanged on failed persist; race refusal shows the backend diagnostic and syncs on next focus |
| Location error / copy notice | header `journal.location` `ErrorNotice` separate from `role="status"` copy notice; copy error `role="alert"` `Could not copy to clipboard.`; notices clear after 2 s, errors after 5 s (short notices, not `ErrorNotice`) |
| Legacy/raw line | neutral `—` chip, raw text; hidden under Show filters other than `All levels (Debug)` |

## Keyboard

| Context | Key | Action |
|---|---|---|
| Main window | `Ctrl+Shift+L` | Open or focus the Journal window (ignores repeat; no Alt/Meta) |
| Journal search | `Ctrl+F` / `Cmd+F` | Focus and select the search input |
| Search input | `Escape` | Clear query; focus moves to the listbox (or level trigger when no records) |
| Detail open | `Escape` | Close detail; focus returns to the selected row (or listbox/level trigger) |
| Listbox / option | `ArrowDown` / `ArrowUp` | Move one selectable row (from none → first); a non-End move away from the last row releases following |
| Listbox / option | `PageDown` / `PageUp` | Move by visible rows − 1 |
| Listbox / option | `Home` / `End` | First / last row (End re-enables following) |
| Listbox / option | `Enter` / `Space` | Open detail for the selected row |
| Rotation divider | `Tab` / `Enter` / `Space` | `View previous log` keeps native behavior; list keys ignore targets outside the listbox and row options |
| Anywhere (no text selected, not in an input) | `c` or `Ctrl+C` / `Cmd+C` | Copy selected raw line ("Copied raw line") |
| List | scroll up / back to bottom | Detach / re-attach following (within one row height of the bottom) |
| Native controls | Tab/Shift+Tab, Enter/Space, `Select` arrows | Standard focus order; focus rings on all controls |

## Accessibility

- List is `role="listbox"` ("Log records", `tabIndex={-1}`); `role="option"` rows carry
  `aria-selected`, 1-based `aria-posinset` among filtered selectable rows and `aria-setsize`;
  roving `tabIndex` `0` is on the selected rendered row, else the first line row. Day separators
  are `role="presentation" aria-hidden="true"`; the rotation divider is `role="presentation"`
  with its native button. Navigation keys are handled only on the listbox or row options so `View
  previous log` works natively; navigation moves DOM focus to the new row (`preventScroll`,
  minimal scroll). Known nit: the divider and button remain inside the listbox DOM.
- Footer segments sit in one polite status region (no `aria-atomic`); `Back to current log` and
  the live-stopped error sit outside. Viewer errors use `ErrorNotice` (`journal.init`/`read`/
  `level`/`location`, `role="alert"`, native `Details`, caller-owned `Retry`); copy notices are
  `role="status"`/`role="alert"`. `Saving…`/`Saved` appear beside the level select and in the
  footer (minor duplicate announcement). Loading screens are statuses. Search has a visible label
  plus `aria-label`; the level select is described by its help and marked invalid on error; chip
  labels are text, never colour-only (error rows also carry a destructive border).
- Initial focus: first settled load focuses the selected/listbox row when selectable rows exist,
  else `Retry` on a read error, else the editable Recording level trigger; `Reset filters` stays
  focusable. Contrast on solid chips: all ≥ 4.5:1 on normal and selected rows in light and dark
  (WARN 6.32/9.56, ERROR 5.11/5.21, DEBUG 4.84/5.55, INFO 12.81/12.66). No animations beyond the
  spinner. Shared baseline: [ui-ux.md](ui-ux.md#accessibility-baseline).

## Narrow layout

Designed for the 640×420 minimum: header and controls wrap; below 880 px the search group takes a
full row and Live moves up; the list fills the remaining height, the detail pane is capped at 45%
of window height with internal scrolling, and the footer wraps. The window cannot resize below
the minimum.

## Polling, live updates, follow and pause

- Loads the newest 1000 lines / at most 1 MiB; if truncated, backfills older lines in 256 KiB
  chunks from offset 0, then polls every 750 ms with one in-flight request. After a live error
  the delay doubles from 750 ms to 1500, 3000 and 4000 ms, resetting on success. Polling
  suspends while hidden and resumes immediately on visibility. The previous log polls every
  1500 ms with a 1-byte lookahead at the end offset to detect replacement.
- Pause buffers raw lines up to 5000 lines / 512 KiB; overflow drops the buffer; rotation while
  paused stops polling; resume reloads the tail on overflow or paused rotation, else appends.
- Following pins the list to the bottom; any non-End keyboard move away from the last row
  releases it, and `End` re-enables it. The pin effect skips only while the detail pane is open
  and the selected record is more than a viewport above the bottom; the next appended batch pins
  again when following is on. Scrolling up detaches following and counting new records shows the
  floating button.
- Rotation resets offset and generation, inserts the divider, keeps reading the new file from the
  start and refreshes info. No server push or new Wails event; controller rules:
  [frontend-state.md](../standards/frontend-state.md#journal-stream-controller).

## Browser mock flags

- Browser mock seeds JSON Lines records (nested attributes, unknown `TRACE`/legacy lines rendered
  raw), a previous log, an in-memory level (`info` initially), appends a synthetic record about
  every 1 s, and opens `/journal.html` in a browser tab.
- Mock controls cover env-locked level and level-save failure, missing/empty files, init/read/
  location failures, restart-required level, rotation every N appends or once, and paused-buffer
  overflow. Mock failure flag names and effects are owned by
  [frontend.md](../standards/frontend.md#backend-selection-and-mock-parity).

## Limitations

- Reads files only: no clear, truncate or export action (rotation is the only lifecycle).
- Polled updates: up to ~750 ms latency; polling pauses while hidden.
- The whole file (≤ 25 MiB cap) loads in memory; fixed-row (28 px) virtual list, not a resizable
  or sortable table.
- No regex search, structured attribute filter or per-level highlight beyond chips.
- "Open file location" is Windows-only; no theme toggle here; fixed log path
  (`<configDir>/lily.log`).
- Legacy/unparsable lines are hidden under Show filters other than `All levels (Debug)` while
  remaining in the file; env/`.env` locks the level select.
- Non-blocking conformance nits: level status appears beside the select and in the footer (a
  screen reader may announce it twice); the rotation divider lives inside the listbox DOM.
- Record text stays technical and verbatim. Viewer errors follow the shared `ErrorNotice` policy
  (item 61); copy failures stay short inline header notices without `Details`.
- Frontend Journal component tests are pending ([testing.md](../standards/testing.md)).

## Verification and pending gates

- Behaviour is verified by implementation and manual checking; component tests are pending
  ([testing.md](../standards/testing.md)). The logging contract (redaction, rotation, read
  guarantees) is verified under [architecture/journal.md](../architecture/journal.md); there is
  no hardware gate for the Journal.

## References

- [ADR-0017 journal window and JSONL log](../decisions/0017-journal-window-and-jsonl-log.md)
- [frontend.md](../standards/frontend.md#journal-window-implemented)
- [ui-ux.md](ui-ux.md); [product-decisions.md](../product-decisions.md) (decisions 33, 61)
