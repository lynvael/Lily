# Journal contracts

Status: Current
Scope: logging level and file guarantees, log reader behavior (torn lines, generation tokens,
oversize lines, retries), reserved keys, the Journal service boundary and privacy constraints.
Journal window UI and controls live in [design/journal.md](../design/journal.md); decision
rationale in [ADR-0017 journal window and JSONL log](../decisions/0017-journal-window-and-jsonl-log.md).

## Logging pipeline and level control

One logger writes human-readable text to stderr and JSON Lines to a rotating file; both sinks
share one recording level:

- Each JSON line carries an RFC3339Nano `time`, an uppercase `level`, a `msg` and attributes at
  the top level; source locations are not added.
- Rotation: 25 MiB cap with a single backup, append unbuffered, created with standard user
  permissions. The file rotates at open when already at the cap and before a write that would
  overflow. An oversize record is still written after rotation. Rotation or open errors never
  panic; closing is idempotent. If the log path cannot be opened, bootstrap warns and stays
  stderr-only.
- Level precedence is configuration file < `.env` < process environment. A fresh install
  defaults to debug; an existing configured level applies to both sinks; unknown startup values
  fall back to info, `warning` is accepted as warn, and canonical names are lowercase
  debug/info/warn/error. When the level came from the environment or `.env`, the Journal control
  is locked and changing the level is refused with a locked error.
- Changing the level writes only the log-level key in the configuration file (preserving other
  keys, atomically replacing the file) and then applies it live through the shared level handle.
  A missing file is created; invalid existing JSON is left untouched and reported; the app never
  writes `.env` or environment variables.

## Log reader contract

The reader exposes the active file and its backup, opening, reading and closing per call; it
keeps no file handles, only the file identity behind each generation token. A missing file is
distinguished from an empty one.

- Tail returns the newest complete lines within line and byte caps (defaults 1000 lines and
  1 MiB; maxima 5000 lines and 1 MiB), reports truncation when older content is omitted, and
  returns the next offset. Current reads stop at the last newline so a torn trailing record stays
  unread; the rotated backup is a snapshot and includes a final unterminated line.
- Incremental reads return complete lines from an offset (default 256 KiB, max 1 MiB per call),
  leave a trailing unterminated line unread, and detect rotation when the generation token
  differs, the generation is empty with a non-zero offset, or the file shrank below the offset.
  Rotation resets the offset and returns a new generation. An oversized line is returned from its
  line start to its terminator rather than blocking the stream.
- Generation tokens come from file identity, plus a deterministic shrink token so concurrent
  callers observing the same shrink converge.
- Transient open errors (missing file during rotation, Windows sharing violation) retry for about
  two seconds at a 25 ms interval before failing. Legacy plain-text lines pass through verbatim.

## Reserved keys

`time`, `level`, `msg` and `source` are reserved. A caller attribute with one of those names
would shadow a built-in field under last-wins parsing, and the reader treats `source` as
metadata. A Go-source check rejects any structured log attribute using a reserved key; the
frontend parser skips those keys as attributes.

## Journal UI service

The Journal service is a thin bound boundary over a backend interface. The UI layer declares the
interface and its data objects without importing the logging or configuration packages. The
desktop adapter in `internal/desktop/journal` owns the backend over the log reader, the shared
level, configuration and the window opener, plus the Wails window orchestration; the composition
root wires it ([ADR-0031](../decisions/0031-hybrid-composition-boundaries.md)).

Operations: open the Journal window with optional bounds, read Journal info, read the tail, read
incremental lines, set the recording level, and reveal the log file location.

- Journal info reports log and backup paths, current and maximum file size, whether a backup
  exists, the canonical recording level, whether it is editable, the lock reason (environment or
  `.env`), and whether changes apply live or need a restart.
- Sources are current or previous; requests carry source, line/byte limits, offset and opaque
  generation token. Tail and incremental responses carry the generation, file size, lines, next
  offset, and truncation or rotation flags.
- Normalization is enforced on both sides: unknown sources are rejected; tail defaults 1000 lines
  and 1 MiB with maxima 5000 lines and 1 MiB; incremental default 256 KiB with a 1 MiB maximum;
  negative offsets clamp to zero; absent line lists are empty. Window bounds have a default size
  of 1040×720 and center when position is zero.
- Setting the level canonicalizes it (`warning` to `warn`), refuses when locked, persists first
  and then applies live; a persistence failure leaves the running level unchanged. Calls are
  serialized. Revealing the file opens the system file manager on Windows and errors elsewhere or
  when the file is missing.
- Window orchestration types are desktop-adapter details in `internal/desktop/journal`, not UI
  ports. Frontend bindings are resolved through the optional backend mask; missing bindings
  produce an actionable error to regenerate bindings, and normalization fills missing or legacy
  fields.

## Privacy and legacy compatibility

- Logs never contain secrets or full user text in error logs; provider error snippets are
  redacted before and after truncation ([ports.md](ports.md#shared-error-semantics)).
- Wails' own logger is discarded: binding-call arguments and results can contain user text, and
  Journal polling would amplify returned rows into megabytes. Lily's logger and level are
  unaffected.
- Legacy text lines pass through verbatim. A tolerant frontend parser renders non-JSONL or
  unrecognized records as raw lines so no content is dropped, and raw lines are hidden under
  level filters other than the unfiltered view. There is no forced rotation on upgrade.
- Only the logging subsystem rotates the file; there is no clear or truncate operation.

## Failure and cancellation

- Transient reader open errors retry for about two seconds; persistent errors surface to the
  caller wrapped with the operation.
- Setting the level persists before applying; a failed persist leaves the running level
  unchanged; locked levels refuse.
- Startup rotation and open errors never panic; logging continues on stderr.
- Closing the logger and reader operations are idempotent and safe; the reader keeps no open
  handles.

## Verification and pending gates

- Automated checks cover the logging pipeline, level writing, reserved-key rejection, the UI
  journal service and its desktop backend.
- Frontend journal modules have no automated DOM coverage; manual verification is pending. The
  Node test suite covers pure modules only.
- No pending contract gates.

## References

- [ADR-0017 journal window and JSONL log](../decisions/0017-journal-window-and-jsonl-log.md),
  [ADR-0031 strict composition root](../decisions/0031-hybrid-composition-boundaries.md),
  [ADR-0001 wails v3](../decisions/0001-wails-v3.md),
  [ADR-0009 profiles and secrets](../decisions/0009-profiles-and-secrets.md)
- [design/journal.md](../design/journal.md), [ports.md](ports.md),
  [persistence.md](persistence.md), [runtime.md](runtime.md)
