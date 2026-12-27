# Journal contracts

Status: Current
Scope: logging level and file contracts, the log reader read guarantees (torn lines, generation
tokens, oversize lines, retries), reserved keys, the `JournalService`/`JournalBackend` UI boundary
and privacy constraints. Journal window UI and controls live in
[design/journal.md](../design/journal.md); decision rationale in
[ADR-0017 journal window and JSONL log](../decisions/0017-journal-window-and-jsonl-log.md).

## Logging pipeline and level control

`logging.NewWithFile(level, path, opts...) (*slog.Logger, *Level, io.Closer, error)` returns one
logger writing text to stderr and JSON Lines to the rotating file, a shared `*logging.Level`
handle (`Set`/`String`; `CanonicalLevel`, `ErrInvalidLevel`; invalid `Set` leaves the current
level unchanged) and a closer. The file handler is `slog.NewJSONHandler` with `AddSource` off:
`time` (RFC3339Nano), uppercase `level` (e.g. `"INFO"`), `msg`, and attributes at the top level;
stderr stays human-readable text. Both sinks share one `*slog.LevelVar`. `logging.New(level)` still
returns a stderr text logger and its handle.

- Rotation: `DefaultMaxFileSize` is 25 MiB (`25 << 20`; `WithMaxFileSize` test seam), a single
  `lily.log.1` backup, append unbuffered; directory created (0755) and file mode 0644; rotate at
  open when already at cap and before a write that would overflow; an oversized record is still
  written after rotation; rotation/open errors never panic; close is idempotent. On a path/open
  error bootstrap warns and stays stderr-only.
- Level source and lock: `config.Load()` reports `LogLevelSource` (`default`/`config`/`dotenv`/
  `env`); precedence is config JSON < `.env` < process environment (`LILY_LOG_LEVEL`). A fresh
  install defaults to `debug`; an existing `config.json` `logLevel` applies to both sinks; unknown
  startup values fall back to `info`; `warning` is accepted as `warn`; canonical names are
  lowercase `debug`/`info`/`warn`/`error`. When the source is `env` or `dotenv` the Journal
  control is disabled, `GetJournalInfo.levelLockedReason` is `env`/`dotenv`, and
  `SetRecordingLevel` refuses with `config.ErrLogLevelLocked`.
- `config.WriteLogLevel(level)` updates only `logLevel` in `config.json` (key-preserving JSON map
  round-trip, 2-space indent, atomic replace via `internal/platform/atomicfile.Write`, package
  mutex; `ErrInvalidLogLevel`, `ErrLogLevelLocked`). Missing file is created; invalid existing JSON
  (or non-object) is left untouched and returned as an error; an invalid level returns
  `ErrInvalidLogLevel`. The app never writes `.env` or environment variables.

## Log reader contract

`logging.NewReader(path)` returns a `*Reader` (`Stat`/`Tail`/`Since`/`Path`/`LogPath`/`BackupPath`)
reading the active file and its `.1` backup. It opens, reads and closes per call and keeps no file
handles; only the file identity behind each generation token is remembered (mutex-protected).
`Stat` distinguishes a missing file from an existing empty one (`FileStat{Path, Exists, Size}`).

- `Tail(source, maxLines, maxBytes)` returns the newest complete lines within both caps (defaults
  1000 lines / 1 MiB, maxima 5000 / 1 MiB), `Truncated` when older content was omitted, and
  `NextOffset` after the returned data. Current reads stop at the last newline so a torn trailing
  record stays unread; the previous (rotated) source is a snapshot and **includes** a final
  unterminated line.
- `Since(source, offset, generation, maxBytes)` reads complete lines from an offset (default
  256 KiB, max 1 MiB per call), leaves a trailing unterminated line unread at `NextOffset`,
  detects rotation when the generation token differs, the generation is empty with a non-zero
  offset, or the file shrank below the offset (`Rotated` with offset reset and a new generation),
  and keeps an oversized line (longer than `maxBytes` / capped) by reading from its line start to
  its terminator instead of blocking the stream.
- Generation tokens come from `os.SameFile` identity (new token for a new file identity) plus a
  deterministic shrink token (`<previous>-s<size>`) so concurrent callers observing the same
  shrink converge.
- Transient open errors (missing file during rotation, Windows sharing violation `Errno(32)`) are
  retried for ~2 s (25 ms interval) before failing. Legacy text lines pass through verbatim.

## Reserved keys

`time`, `level`, `msg` and `source` are reserved: a caller attribute named `level`/`time`/`msg`
would shadow a built-in field when parsed last-wins, and the reader relies on `source` as
metadata. `internal/platform/logging/reserved_keys_test.go` (`TestNoReservedSlogAttrKeys`) walks
`internal/`, `adapters/` and `cmd/` Go sources with `go/ast`, resolves `log/slog` import aliases,
and fails on any slog attribute constructor (`slog.String`, `Int`, `Group`, …), `WithGroup` name,
or key/value pair in `Debug`/`Info`/`Warn`/`Error`/`Log`/`Context` variants/`With` that uses a
reserved key. The frontend parser skips those four keys as attributes (`SKIPPED_ATTR_KEYS`).

## Journal UI service

`internal/ui.JournalService` is a thin bound service over the `JournalBackend` interface; `ui`
declares the interface and DTOs and does not import `platform/logging` or `platform/config`.
`internal/bootstrap/journal_adapter.go` implements it over `logging.Reader`, the shared
`logging.Level`, `config.LogLevelSource`/`config.WriteLogLevel` and the window opener
(`internal/bootstrap/journal_window.go`). `Source` is `current` (`lily.log`) or `previous`
(`lily.log.1`); invalid sources are rejected.

`JournalBackend` methods (mirrored 1:1 by `JournalService`, `NewJournalService(backend)`):
`OpenJournal(bounds *JournalBounds) error`, `GetJournalInfo() (JournalInfo, error)`,
`ReadJournalTail(req JournalTailRequest) (JournalTail, error)`, `ReadJournalSince(req
JournalSinceRequest) (JournalBatch, error)`, `SetRecordingLevel(level string)
(RecordingLevelResult, error)`, `OpenJournalLocation(source string) error`.

DTOs:
- `JournalBounds{Width, Height, X, Y int}` (zero size = default 1040×720; zero x/y = centered).
- `JournalInfo{LogPath, BackupPath string, FileSizeBytes, MaxFileSizeBytes int64,
  BackupAvailable bool, RecordingLevel string (canonical debug|info|warn|error), LevelEditable
  bool, LevelLockedReason string (""|"env"|"dotenv"), AppliesLive bool (true in production),
  RestartRequired bool (false in production)}`.
- `JournalTailRequest{Source string, MaxLines int, MaxBytes int64}`; `JournalTail{Source,
  Generation string (opaque file identity token), FileSizeBytes int64, Truncated bool, Lines
  []string (always non-nil), NextOffset int64}`.
- `JournalSinceRequest{Source string, OffsetBytes int64, Generation string, MaxBytes int64}`;
  `JournalBatch{Generation string, FileSizeBytes int64, Lines []string (always non-nil),
  NextOffset int64, Rotated bool}`.
- `RecordingLevelResult{RecordingLevel string, Persisted, AppliedLive bool}`.

Normalization (UI and reader both enforce): source must be `current`/`previous`; tail defaults
1000 lines / 1 MiB (max 5000 lines / 1 MiB); since default 256 KiB (max 1 MiB); negative offset
→ 0; nil `lines` → `[]`. Errors are wrapped with the operation (`ui: open journal: …`, `ui: read
journal tail: …`, `ui: set recording level: …`). `SetRecordingLevel` canonicalizes the level
(`warning` → `warn`), refuses when locked by env/`.env` (`config.ErrLogLevelLocked`), persists
first (`config.WriteLogLevel`) and then applies via the shared `logging.Level` handle — a persist
failure leaves the running level unchanged — and returns `{recordingLevel, persisted: true,
appliedLive: true}` (calls are serialized). `OpenJournalLocation` reveals the file in Explorer on
Windows (missing file or non-Windows → error). Window orchestration types
(`journalWindowOrchestrator`, `wailsJournalHost`, `journalWindowHandle`, `journalWindowOpener`,
`journalMainWindow`) live in `internal/bootstrap/journal_window.go` and are not UI ports.

Frontend mirror: `getBackend().openJournal`/`getJournalInfo`/`readJournalTail`/
`readJournalSince`/`setRecordingLevel`/`openJournalLocation` with the optional
`journalservice.js` `import.meta.glob` mask (missing bindings throw an actionable error to run
`wails3 generate bindings`; `normalizeJournalInfo` etc. fill missing/legacy fields). Platform
logging/config types (`logging.Level`, `logging.Reader`, `config.WriteLogLevel`) are concrete
`platform` APIs consumed only by bootstrap.

## Privacy and legacy compatibility

- Logs never contain secrets or full user text in error logs; provider error snippets are redacted
  before and after truncation ([ports.md](ports.md#shared-error-semantics)).
- Wails' own logger is discarded (`slog.New(slog.DiscardHandler)`): Wails binding-call arguments
  and results could include user text and the Journal's polling would amplify them; Lily's logger
  and the shared live recording level are unchanged.
- Legacy text lines pass through verbatim; a tolerant frontend parser renders non-JSONL or
  unrecognized records as raw lines so no content is dropped, and raw lines are hidden under level
  filters other than `All levels (Debug)`. No forced rotation on upgrade.
- The file is rotated only by the logging subsystem; there is no clear/truncate operation.

## Failure and cancellation

- Transient reader open errors retry ~2 s (25 ms interval); persistent errors surface to the
  caller (wrapped by the UI operation).
- `SetRecordingLevel` persists before applying; a failed persist leaves the running level
  unchanged; locked levels (`env`/`dotenv`) refuse with `config.ErrLogLevelLocked`.
- Rotation/open errors at startup never panic; bootstrap warns and keeps stderr-only logging.
- `Close` on the logging closer and `Reader` operations are idempotent/safe; the reader keeps no
  open handles.

## Verification and pending gates

- Tests: `internal/platform/logging` (`logging_test.go`, `logfile_test.go`,
  `reserved_keys_test.go`), `internal/platform/config` (`config_test.go`, `WriteLogLevel`),
  `internal/ui/journal_service_test.go`, `internal/bootstrap/journal_adapter_test.go`,
  `journal_window_test.go` (see
  [ADR-0017 journal window and JSONL log](../decisions/0017-journal-window-and-jsonl-log.md)).
- Frontend pure journal modules are not covered by an automated DOM runner (manual verification
  pending); the `node:test` suite covers only pure store modules.
- No pending contract gates.

## References

- [ADR-0017 journal window and JSONL log](../decisions/0017-journal-window-and-jsonl-log.md),
  [ADR-0001 wails v3](../decisions/0001-wails-v3.md),
  [ADR-0009 profiles and secrets](../decisions/0009-profiles-and-secrets.md)
- [design/journal.md](../design/journal.md), [ports.md](ports.md),
  [persistence.md](persistence.md), [runtime.md](runtime.md)
