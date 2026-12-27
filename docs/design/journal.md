# Journal Window

Status: Current
Scope: Journal log-viewer window — window model, entry points, layout, controls, list and detail, states,
keyboard, accessibility, narrow layout, polling/follow/pause and mock flags. Logging, redaction,
rotation and read guarantees belong to [architecture/journal.md](../architecture/journal.md); shared UX
in [ui-ux.md](ui-ux.md). Module-level frontend detail:
[frontend.md](../standards/frontend.md#journal-window-implemented).

## Window model and entry

- Named Wails window `"journal"` (`Title: "Journal — Lily"`, URL `/journal.html`, second Vite entry),
  opened idempotently: an open window is restored and focused; closing destroys it and a later open
  creates a new one. A **separate window**, not a main-app screen.
- Default 1040×720, minimum 640×420, clamped to the primary work area (centered unless saved bounds
  carry a position). Bounds live in `localStorage` `lily.journal.bounds`, written by the window itself
  (debounced 300 ms on resize/focus/blur, flushed on `beforeunload`) and read by the main window before
  `OpenJournal`.
- **Entry points**: the main window's `Journal` sidebar item (below a divider) and the global
  `Ctrl+Shift+L` shortcut (ignores key repeat; no Alt/Meta) — the only entry points. Closing the main
  window quits Lily even while the Journal is open; closing the Journal does not quit.
- Theme follows `lily.theme` (`dark` unless `"light"`), applied before mount in `journal.html` and kept
  in sync through the `storage` event; no toggle here.
- No new Wails events; the Journal polls. Loading and unavailable states are in States.

## Layout

1. **Header**: `h1` "Journal" + size line (`X of Y` against the 25 MiB cap, e.g. `1.2 MiB of 25 MiB`;
   ` — rotates soon` at ≥ 95%), the log path (mono, middle-truncated to 72 chars, full path in `title`),
   the `Log file` select (`Current log (lily.log)` / `Previous log (lily.log.1)`, previous disabled when
   no backup exists), buttons `Copy` (visible raw records, disabled at 0, title `Copy N visible
   records`) and `Open file location` (title "Open the log file location"), the inline copy notice
   element (`role="status"` / `role="alert"`; strings and clear timers in States), and below the
   header row a local `ErrorNotice` for a failed `Open file location` (`journal.location`,
   explanation + optional `Details`, `Retry` calling the open-location call again for the current
   source). Each open-location attempt increments an attempt counter and only its response applies
   while it is the latest attempt; switching the log source clears the location error and
   invalidates any in-flight attempt, so a stale source response cannot set or clear the error.
2. **Controls**: **Recording level** (`Select` Debug/Info/Warn/Error with per-level help: "Records Debug
   and above — everything, including voice diagnostics — to lily.log and stderr.", "Records Info, Warn
   and Error to lily.log and stderr.", "Records Warn and Error only to lily.log and stderr.", "Records
   Error only to lily.log and stderr."; disabled and visually explained when `levelEditable` is false;
   inline status text beside the select, and on failure an `ErrorNotice` `journal.level` with
   explanation + optional `Details`, `Retry` retrying the attempted level, `Retrying…` while saving).
   **Show** (`Select`: `All levels
   (Debug)`, `Info and above`, `Warn and above`, `Error only`; hint names the level, e.g. "Showing Info
   and above — lower-level records are hidden."). **Search** (`Input type="search"` placeholder "Search
   records…", `aria-label="Search log records"`, clear `X` `aria-label="Clear search"`;
   case-insensitive substring over the raw line). **Live** (`Pause`/`Resume` with titles "Pause live
   updates"/"Resume live updates"; `Following`/`Follow tail` with titles "Stop following the tail"/"Follow
   the tail"; changing-label action buttons without `aria-pressed`, disabled in snapshot mode with title
   "Not available for a saved log").
3. **List**: virtualized `role="listbox"` `aria-label="Log records"`; fixed 28 px rows, 10-row overscan,
   top/bottom spacers — bounded DOM while the whole file (≤ 25 MiB) lives in memory. A floating "↓ N new
   record(s)" button appears bottom-right when following is off and new lines arrived.
4. **Detail** (`role="region"` `aria-label="Selected record"`, max 45% height, internal scroll): header
   shows local `YYYY-MM-DD HH:MM:SS.mmm` (or `—` for raw lines), level chip (`—` for raw), the message
   (or raw line), and buttons `Copy record` (pretty JSON for records, raw otherwise), `Copy raw line`,
   `Close record` (`aria-label="Close record"`); body is a scrollable pre-wrapped monospace `<pre>`. A
   raw/unparsable line shows raw text; a record shows pretty JSON including `time`/`level`/`msg`/`source`.
5. **Footer**: one `role="status" aria-live="polite"` region (no `aria-atomic`) holding `·`-separated
   status segments and a trailing level-status segment (state strings in States); the `Back to current
   log` action (snapshot mode) sits **outside** the status region after a separator. While live
   updates are stopped by an error, the footer instead shows a local `ErrorNotice` (`journal.read`,
   explanation + optional `Details`, `Retry` calling the live retry) beside a status count span; the
   list stays usable and this notice is not inside the status region. Counts debounce 500 ms.

## Row anatomy and level chips

- Each selectable row (fixed 28 px, monospace, selected accent, hover muted, inset `focus-visible` ring)
  shows: local clock `HH:MM:SS.mmm` (muted, tabular numbers), a level chip (`DEBUG`/`INFO`/`WARN`/
  `ERROR`, or `—` for a raw line), and a truncated message — for records `msg` + muted `key=value`
  attributes; for raw lines the raw text. Error rows also carry a destructive left border.
- Chips are **solid** (opaque, independent of the row background): debug/raw neutral, info secondary,
  warn `bg-warning text-warning-foreground`, error `bg-destructive text-destructive-foreground`. Tokens
  in `styles/globals.css`: light `--warning: oklch(0.48 0.13 70)` / `--warning-foreground: oklch(0.98
  0.01 70)`, `--destructive: oklch(0.55 0.22 27)` / `--destructive-foreground: oklch(0.98 0.01 27)`;
  dark `--warning: oklch(0.8 0.14 78)` / `--warning-foreground: oklch(0.2 0.03 78)`, `--destructive:
  oklch(0.64 0.19 25)` / `--destructive-foreground: oklch(0.17 0.02 25)`; mapped as `--color-warning`/
  `--color-destructive` families.
- Non-selectable **day separators** (`role="presentation" aria-hidden="true"`, `── YYYY-MM-DD ──`) only
  when shown records span more than one local date. A non-selectable **rotation divider** (`role=
  "presentation"` wrapper inside the listbox DOM with the text and a native `View previous log` button)
  reads `Log rotated at HH:MM:SS — earlier records are in the previous log`; the button switches the
  source select to the previous log. Lines load in 400-line slices with idle yields so large tails do
  not block input.

## Recording level vs Show

- `Recording level` changes what Lily **records** (both `lily.log` JSON Lines and stderr; persisted in
  `config.json` `logLevel`; live via the shared level handle; disabled and explained when
  `LILY_LOG_LEVEL` comes from `.env` or the process environment).
- `Show` only filters what is **displayed** from loaded lines (default `All levels (Debug)`); raw/legacy
  lines have no level and pass only `All levels`.
- Changing either never rewrites the log file; there is no clear/truncate control (rotation is the only
  lifecycle).

## States

| State | UI |
|---|---|
| Journal loading (first `getJournalInfo`) | full-window `role="status"` spinner + `Loading journal…` |
| Journal unavailable (backend init before mount, first info load failed, full-window fallback) | heading `Journal unavailable` + `ErrorNotice` (`journal.init`: explanation + optional `Details`, `Retry` re-running init/info refresh or reloading after a backend-init failure) + `The main Lily window is still usable.` |
| Loading log (tail read) | list area `role="status"` spinner + `Loading log…` (backfill continues silently on top) |
| No log file yet (missing current file on first tail or live poll) | `No log file yet — records appear here as Lily writes them.` + full path; polling flips to the list when the file appears |
| Empty log file (0 bytes) | `The log file is empty — Lily writes records to this file as it runs.` |
| Bytes but no complete line yet (e.g. a torn line) | `The log file has no complete lines yet — records appear here once a line finishes writing.` |
| Read error (tail/backfill failure other than missing file) | `ErrorNotice` (`journal.read`, `role="alert"`: explanation "Could not read the Journal log.", optional `Details`, `Retry` retrying the load; initial focus goes to that Retry when no row is selectable) |
| No matches (filters exclude every loaded line) | `No records match the current filters.` + `Reset filters` (clears search, Show = All levels) |
| Live stopped (poll error) | footer `ErrorNotice` (`journal.read`: explanation + optional `Details`, `Retry` calling the live retry) beside `N shown of M records`; notice outside the status region; list stays usable; backoff in Polling |
| Paused | footer `Paused — N new records`, `Paused — new records exceed the buffer; resume to reload` on overflow (no count claim when the exact number is unknown), or `Paused — log rotated; resume to reload` after a paused rotation, plus counts; `Resume` reloads the tail on overflow/rotation, else appends buffered lines |
| Snapshot (previous log) | footer `Snapshot · Previous log (lily.log.1) · N records` + `Back to current log` outside the status region; counts show previous-log totals; replaced backup → reload + status "Previous log was replaced by a newer rotation." |
| Rotating | rotation divider inserted (`Log rotated at HH:MM:SS …` + `View previous log`); footer `Log file is rotating…` for 700 ms |
| Live, following | footer `● Live` + `Following` + `N shown of M records` |
| Not following (scrolled up) | footer `● Live · Not following`; floating `↓ N new record(s)`; re-attaching rules in Polling |
| Level saving / saved | select disabled; `Saving…` beside the select and in the footer; `Saved` flash (2 s) both places + "Applies to records written from now on." after a live save; `getJournalInfo` refreshed |
| Env-locked level (`env`/`dotenv`) | select disabled; help `Controlled by the LILY_LOG_LEVEL environment variable.`; no save controls active |
| Level not live (mock/legacy `appliedLive=false`; production always live) | note `Saved — applies from the next start (currently recording X).`; also shown initially when the info reports `restartRequired`/`!appliesLive` and editable, while production always applies live |
| Level save error | select re-enabled on the current level; `ErrorNotice` (`journal.level`, `role="alert"`: explanation "Could not change the recording level.", optional `Details`, `Retry` retries the attempted level, `Retrying…` while saving); running level unchanged when persist failed; no duplicate footer level-error line |
| Level save refused because locked (race) | `ErrorNotice` `journal.level` with the backend diagnostic; select syncs to `getJournalInfo` on next focus |
| Location error | header `ErrorNotice` (`journal.location`, `role="alert"`: explanation + optional `Details`, `Retry` calling open-location again for the current source); separate from the copy notice; cleared on success or source change; an attempt counter + source change guard ignores stale responses so an old attempt never sets or clears the error after a source switch |
| Copy notice | header `role="status"` `Copied N records` / `Copied record` / `Copied raw line`; `role="alert"` destructive `Could not copy to clipboard.`; notices clear after 2 s, errors after 5 s (copy failures stay short inline notices, not `ErrorNotice`) |
| Legacy/raw line | neutral `—` chip, raw text in row and detail; hidden under `Show` filters other than `All levels (Debug)` |

## Keyboard

| Context | Key | Action |
|---|---|---|
| Main window | `Ctrl+Shift+L` | Open or focus the Journal window (ignores key repeat; no Alt/Meta) |
| Journal search | `Ctrl+F` / `Cmd+F` | Focus and select the search input |
| Search input | `Escape` | Clear the query; focus moves to the listbox (or the Recording level trigger when there are no records) |
| Detail open | `Escape` | Close the detail pane; focus returns to the selected row (or the listbox/level trigger) |
| Listbox / option | `ArrowDown` / `ArrowUp` | Move one selectable row (from none → first row); a non-End move landing away from the last row releases following |
| Listbox / option | `PageDown` / `PageUp` | Move by visible rows − 1 |
| Listbox / option | `Home` / `End` | First row / last row (End re-enables following) |
| Listbox / option | `Enter` / `Space` | Open the detail pane for the selected row |
| Rotation divider | `Tab` / `Enter` / `Space` | `View previous log` keeps native behavior (list navigation keys ignored for targets outside the listbox and `[data-journal-row]` options) |
| Anywhere (no text selected, not in an input) | `c` or `Ctrl+C` / `Cmd+C` | Copy the selected raw line ("Copied raw line") |
| List | scroll up / back to bottom | Detach / re-attach following (within one row height of the bottom) |
| Native controls | Tab/Shift+Tab, Enter/Space on buttons, arrows in `Select` | Standard focus order; focus rings on all controls |

## Accessibility

- The list is `role="listbox"` (`aria-label="Log records"`, `tabIndex={-1}`) with `role="option"` rows
  carrying `aria-selected`, 1-based `aria-posinset` among selectable filtered rows and `aria-setsize` =
  selectable count; roving `tabIndex` `0` is on the selected row when rendered, else the first rendered
  line row. Day separators are `role="presentation" aria-hidden="true"`; the rotation divider is a
  `role="presentation"` wrapper with its native button. Navigation keys are handled only on the listbox
  or inside a `[data-journal-row]` option, so `Enter`/`Space` on `View previous log` works natively;
  list navigation moves DOM focus to the newly selected rendered row (`preventScroll`, then minimal
  scroll). Known non-blocking nit: the rotation divider and its button remain inside the listbox DOM.
- Status text stays outside action buttons: footer segments in one polite `role="status"` region (no
  `aria-atomic`) with `Back to current log` outside after a separator; the live-stopped footer
  `ErrorNotice` sits beside a count status span, not inside the status region. Viewer errors use
  `ErrorNotice` (`journal.init`/`journal.read`/`journal.level`/`journal.location`, `role="alert"`,
  native `Details` for diagnostics, caller-owned `Retry`); header copy notices are
  `role="status"`/`role="alert"`; `Saving…`/`Saved` beside the level select are repeated in the footer
  (minor duplicate-announcement nit); loading screens are statuses. Search has a visible label +
  `aria-label`; the level select is described by its help and `aria-invalid` on error; chip labels
  are text (`DEBUG`/`INFO`/`WARN`/`ERROR`/`—`), not color-only (error rows also have a destructive
  left border).
- Initial focus: on first settled load focus goes to the selected/listbox row when selectable rows
  exist, else `Retry` on a read error (`retryLoadButtonRef`), else the Recording level trigger when
  editable; "Reset filters" stays focusable in the no-matches state. Other focus moves are in
  Keyboard.
- Contrast (solid chips, opaque, independent of row background; OKLCH→sRGB→WCAG): `WARN` 6.32:1 light /
  9.56:1 dark, `ERROR` 5.11:1 / 5.21:1, `DEBUG` 4.84:1 / 5.55:1, `INFO` 12.81:1 / 12.66:1 — all ≥ 4.5:1
  on normal and selected rows. No animations beyond the existing spinner.

## Narrow layout

Designed for narrow widths given the 640×420 minimum: header and controls wrap; below 880 px the search
group becomes full-width on its own row and the Live group moves up; the list fills the remaining height
and the detail pane is capped at 45% of window height with internal scrolling; the footer wraps. The
window is not resizable below the minimum.

## Polling, live updates, follow and pause

- The client loads the newest 1000 lines / at most 1 MiB of the source; if truncated it backfills older
  lines in 256 KiB chunks from offset 0, then polls `readJournalSince` every 750 ms with one in-flight
  request; after a live error the delay doubles from 750 ms to 1500, 3000, 4000 ms and resets on
  success; polling is suspended while the window is hidden and resumes immediately on visibility. The
  previous log is polled every 1500 ms with a 1-byte lookahead at the end offset to detect replacement.
- Pause buffers raw lines up to 5000 lines / 512 KiB; overflow drops the buffer; a rotation observed
  while paused stops polling; resume reloads the tail on overflow or paused rotation, otherwise appends
  the buffered lines.
- Following pins the list to the bottom; any non-End keyboard move (Arrow/Page/Home) that lands away from
  the last row releases following, and `End` re-enables it; the pin effect skips only while the detail
  pane is open and the selected record is more than a viewport above the bottom (so the selected record
  stays visible), and the next appended batch pins to bottom again when following is on; scrolling up
  detaches following and counting new records shows the floating button.
- Rotation resets offset/generation, inserts the rotation divider (States), keeps reading the new file
  from the start, and refreshes `getJournalInfo` (backup availability/size). There is no server push and
  no new Wails event.

## Browser mock flags

`mockBackend.ts` (browser development): `lily.journal.mockEnvLock=1` locks the level (`levelLockedReason:
"env"`, `setRecordingLevel` throws); `lily.journal.mockNoFile=1` makes reads fail with a no-such-file
error; `lily.journal.mockInitError=1` makes journal info fail; `lily.journal.mockReadError=1` makes
tail/since reads fail (read error); `lily.journal.mockLocationError=1` makes open-location fail;
`lily.journal.mockRestartRequired=1` returns `appliedLive: false`; `lily.journal.mockLevelError=1`
makes `setRecordingLevel` throw a config-write error; `lily.journal.mockRotateEvery=<n>` rotates after n
synthetic appends; `lily.journal.mockRotateOnce=1` forces one rotation on the next append;
`lily.journal.mockOverflow=1` appends one oversized (>512 KiB) record once on the next append (checks
the paused overflow status). The mock
seeds JSON Lines records (nested attrs, unknown `TRACE`/legacy lines rendered raw), a previous log,
in-memory level (`info` initially), and appends a synthetic record about every 1 s; `openJournal` opens
`/journal.html` in a browser tab.

## Limitations

- The Journal reads files only: no clear, truncate or export action (rotation is the only lifecycle).
- Updates are polled (no push): new records appear with up to ~750 ms latency; polling pauses while the
  window is hidden.
- The whole current or previous file (≤ 25 MiB cap) is loaded in memory; the list is a fixed-row (28 px)
  virtual window, not a table with resizing or sorting.
- Legacy/unparsable lines have no level and are hidden under `Show` filters other than `All levels
  (Debug)` while remaining in the file (and visible in the OS-opened file).
- No regex search, no structured attribute filter, no per-level highlight beyond the chips.
- No level control when `LILY_LOG_LEVEL` comes from `.env` or the process environment (it overrides
  `config.json` and locks the select).
- "Open file location" is Windows-only. The theme has no toggle here (follows `lily.theme` via `storage`).
- The log path is fixed (`<configDir>/lily.log`).
- Recording-level status renders both beside the select and in the footer (two status nodes; a screen
  reader may announce it twice); the rotation divider lives inside the `role="listbox"` DOM
  (non-blocking conformance nit).
- Record text stays technical and verbatim (never rewritten or translated). The Journal viewer's own
  init, read (initial load and live stop), recording-level and open-location errors follow the shared
  `ErrorNotice` policy (item 61: English explanation + action, native `Details` with the bounded
  original diagnostic when present, `Retry` where it repeats the failed call). Copy failures stay
  short inline header notices (`Could not copy to clipboard.`) without `Details`.
- Frontend Journal modules have no unit tests yet (Vitest planned; `lib/uiFailure.ts` covers the
  Journal operation copy).

## Verification and pending gates

- Rules rely on `frontend/journal.html`, `frontend/src/journal/**`, `frontend/src/features/journal/**`
  and `frontend/src/components/common/ErrorNotice.tsx`; behaviour was verified by implementation and
  manual checking; component tests are pending ([testing.md](../standards/testing.md)).
- Pending: none hardware-related for the Journal; the logging contract (redaction, rotation, read
  guarantees) is verified under [architecture/journal.md](../architecture/journal.md).

## References

- [ADR-0017 journal window and JSONL log](../decisions/0017-journal-window-and-jsonl-log.md) — Journal
  decisions
- [frontend.md](../standards/frontend.md#journal-window-implemented) — Journal module detail
- [ui-ux.md](ui-ux.md); [product-decisions.md](../product-decisions.md) (decisions 33, 61)
