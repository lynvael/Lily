// Package logging configures the application's slog logger.
package logging

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

const (
	defaultMaxFileSize = 25 << 20
	logDirMode         = 0o755
	logFileMode        = 0o644
)

// DefaultMaxFileSize is the log file rotation cap (25 MiB).
const DefaultMaxFileSize int64 = defaultMaxFileSize

// ErrInvalidLevel reports a recording level outside debug/info/warn/error.
var ErrInvalidLevel = errors.New("logging: invalid level")

// CanonicalLevel normalizes a recording level name to its canonical lowercase
// form (debug, info, warn, error). "warning" is accepted as "warn".
func CanonicalLevel(level string) (string, error) {
	switch strings.ToLower(strings.TrimSpace(level)) {
	case "debug":
		return "debug", nil
	case "info":
		return "info", nil
	case "warn", "warning":
		return "warn", nil
	case "error":
		return "error", nil
	default:
		return "", fmt.Errorf("%w: %q", ErrInvalidLevel, level)
	}
}

// Level is the live recording level shared by the logger's sinks.
type Level struct {
	value *slog.LevelVar
}

func newLevel(initial string) *Level {
	levelVar := new(slog.LevelVar)
	levelVar.Set(parseLevel(initial))
	return &Level{value: levelVar}
}

// Set changes the level for every handler built from this handle. Invalid
// levels leave the current level unchanged.
func (l *Level) Set(level string) error {
	canonical, err := CanonicalLevel(level)
	if err != nil {
		return err
	}
	if l == nil || l.value == nil {
		return errors.New("logging: level handle unavailable")
	}
	l.value.Set(slogLevel(canonical))
	return nil
}

// String returns the current level as canonical lowercase.
func (l *Level) String() string {
	if l == nil || l.value == nil {
		return "info"
	}
	return canonicalSlogLevel(l.value.Level())
}

func slogLevel(canonical string) slog.Level {
	switch canonical {
	case "debug":
		return slog.LevelDebug
	case "warn":
		return slog.LevelWarn
	case "error":
		return slog.LevelError
	default:
		return slog.LevelInfo
	}
}

func canonicalSlogLevel(level slog.Level) string {
	switch level {
	case slog.LevelDebug:
		return "debug"
	case slog.LevelWarn:
		return "warn"
	case slog.LevelError:
		return "error"
	default:
		return "info"
	}
}

// Option configures NewWithFile.
type Option func(*fileOptions)

// WithMaxFileSize overrides the log file size cap (default 25 MiB).
func WithMaxFileSize(bytes int64) Option {
	return func(opts *fileOptions) {
		if bytes > 0 {
			opts.maxFileSize = bytes
		}
	}
}

type fileOptions struct {
	maxFileSize int64
}

// New returns a text logger on stderr and its live level handle. Startup
// values are tolerant: unknown or empty levels fall back to info.
func New(level string) (*slog.Logger, *Level) {
	handle := newLevel(level)
	handler := slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: handle.value})
	return slog.New(handler), handle
}

// NewWithFile returns a logger that writes text records to stderr and JSON
// Lines records to path, both filtered by one shared level handle that can be
// changed live. The file rotates to a single .1 backup when its size cap would
// be exceeded. If the file cannot be opened it returns a usable stderr-only
// logger and level handle plus an error; otherwise the returned closer must be
// closed at shutdown.
func NewWithFile(level, path string, opts ...Option) (*slog.Logger, *Level, io.Closer, error) {
	handle := newLevel(level)
	stderrHandler := slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: handle.value})
	stderrLogger := slog.New(stderrHandler)
	fileOpts := fileOptions{maxFileSize: defaultMaxFileSize}
	for _, opt := range opts {
		opt(&fileOpts)
	}
	writer, err := openRotatingWriter(path, fileOpts.maxFileSize)
	if err != nil {
		return stderrLogger, handle, nil, err
	}
	handler := &fanoutHandler{handlers: []slog.Handler{
		stderrHandler,
		slog.NewJSONHandler(writer, &slog.HandlerOptions{Level: handle.value}),
	}}
	return slog.New(handler), handle, writer, nil
}

// parseLevel is tolerant for startup values: empty and unknown levels fall
// back to info. The fresh-install debug default is a config decision.
func parseLevel(level string) slog.Level {
	switch strings.ToLower(strings.TrimSpace(level)) {
	case "debug":
		return slog.LevelDebug
	case "warn", "warning":
		return slog.LevelWarn
	case "error":
		return slog.LevelError
	default:
		return slog.LevelInfo
	}
}

// fanoutHandler forwards records to every handler that accepts their level.
type fanoutHandler struct {
	handlers []slog.Handler
}

func (h *fanoutHandler) Enabled(ctx context.Context, level slog.Level) bool {
	for _, handler := range h.handlers {
		if handler.Enabled(ctx, level) {
			return true
		}
	}
	return false
}

func (h *fanoutHandler) Handle(ctx context.Context, record slog.Record) error {
	errs := make([]error, 0, len(h.handlers))
	for _, handler := range h.handlers {
		if !handler.Enabled(ctx, record.Level) {
			continue
		}
		if err := handler.Handle(ctx, record.Clone()); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

func (h *fanoutHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	if len(attrs) == 0 {
		return h
	}
	next := make([]slog.Handler, len(h.handlers))
	for i, handler := range h.handlers {
		next[i] = handler.WithAttrs(attrs)
	}
	return &fanoutHandler{handlers: next}
}

func (h *fanoutHandler) WithGroup(name string) slog.Handler {
	if name == "" {
		return h
	}
	next := make([]slog.Handler, len(h.handlers))
	for i, handler := range h.handlers {
		next[i] = handler.WithGroup(name)
	}
	return &fanoutHandler{handlers: next}
}

// rotatingWriter appends to one log file, rotating it to a single .1 backup
// when a write would exceed the size cap.
type rotatingWriter struct {
	mu         sync.Mutex
	path       string
	backupPath string
	maxBytes   int64
	file       *os.File
	size       int64
	isClosed   bool
}

func openRotatingWriter(path string, maxBytes int64) (*rotatingWriter, error) {
	if err := os.MkdirAll(filepath.Dir(path), logDirMode); err != nil {
		return nil, fmt.Errorf("logging: create log directory: %w", err)
	}
	w := &rotatingWriter{
		path:       path,
		backupPath: path + ".1",
		maxBytes:   maxBytes,
	}
	if err := w.open(); err != nil {
		return nil, err
	}
	if maxBytes > 0 && w.size >= maxBytes {
		if err := w.rotate(); err != nil {
			_ = w.Close()
			return nil, err
		}
	}
	return w, nil
}

func (w *rotatingWriter) open() error {
	f, err := os.OpenFile(w.path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, logFileMode)
	if err != nil {
		return fmt.Errorf("logging: open log file: %w", err)
	}
	info, err := f.Stat()
	if err != nil {
		_ = f.Close()
		return fmt.Errorf("logging: stat log file: %w", err)
	}
	w.file = f
	w.size = info.Size()
	return nil
}

// rotate closes the active file, moves it to .1 and opens a fresh active file.
func (w *rotatingWriter) rotate() error {
	if w.file != nil {
		err := w.file.Close()
		w.file = nil
		w.size = 0
		if err != nil {
			return fmt.Errorf("logging: close log file: %w", err)
		}
	}
	// Windows rename fails over an existing backup; a removal failure surfaces on rename.
	_ = os.Remove(w.backupPath)
	if err := os.Rename(w.path, w.backupPath); err != nil && !errors.Is(err, fs.ErrNotExist) {
		if reopenErr := w.open(); reopenErr != nil {
			return errors.Join(fmt.Errorf("logging: rotate log file: %w", err), reopenErr)
		}
		return fmt.Errorf("logging: rotate log file: %w", err)
	}
	if err := w.open(); err != nil {
		return err
	}
	return nil
}

func (w *rotatingWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.isClosed {
		return 0, fmt.Errorf("logging: write log file: %w", fs.ErrClosed)
	}
	if w.file == nil {
		if err := w.open(); err != nil {
			return 0, err
		}
	}
	if w.maxBytes > 0 && w.size > 0 && w.size+int64(len(p)) > w.maxBytes {
		if err := w.rotate(); err != nil {
			if w.file == nil {
				return 0, err
			}
			n, writeErr := w.file.Write(p)
			w.size += int64(n)
			return n, errors.Join(err, writeErr)
		}
	}
	n, err := w.file.Write(p)
	w.size += int64(n)
	return n, err
}

// Close closes the active file and is safe to call more than once.
func (w *rotatingWriter) Close() error {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.isClosed = true
	if w.file == nil {
		return nil
	}
	err := w.file.Close()
	w.file = nil
	if err != nil {
		return fmt.Errorf("logging: close log file: %w", err)
	}
	return nil
}
