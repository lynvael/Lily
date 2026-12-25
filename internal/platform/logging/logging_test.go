package logging_test

import (
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/lynvael/Lily/internal/platform/logging"
)

func captureStderr(t *testing.T, run func()) string {
	t.Helper()
	old := os.Stderr
	r, w, err := os.Pipe()
	require.NoError(t, err)
	os.Stderr = w
	defer func() { os.Stderr = old }()

	run()
	require.NoError(t, w.Close())

	output, err := io.ReadAll(r)
	require.NoError(t, err)
	require.NoError(t, r.Close())
	return string(output)
}

func logAllLevels(logger *slog.Logger) {
	logger.Debug("debug-msg")
	logger.Info("info-msg")
	logger.Warn("warn-msg")
	logger.Error("error-msg")
}

func readLogFile(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	require.NoError(t, err)
	return string(data)
}

// readJSONRecords parses a JSON Lines log file and returns the records keyed
// by nothing; every line must be a valid JSON object.
func readJSONRecords(t *testing.T, path string) []map[string]any {
	t.Helper()
	content := readLogFile(t, path)
	if content == "" {
		return []map[string]any{}
	}
	trimmed := strings.TrimSuffix(content, "\n")
	if strings.HasSuffix(content, "\n\n") {
		t.Fatalf("unexpected blank line in %s", path)
	}
	lines := strings.Split(trimmed, "\n")
	records := make([]map[string]any, 0, len(lines))
	for i, line := range lines {
		var record map[string]any
		err := json.Unmarshal([]byte(line), &record)
		require.NoErrorf(t, err, "line %d is not valid JSON: %q", i+1, line)
		records = append(records, record)
	}
	return records
}

func recordMessages(records []map[string]any) []string {
	out := make([]string, 0, len(records))
	for _, record := range records {
		out = append(out, fmt.Sprint(record["msg"]))
	}
	return out
}

func TestNew(t *testing.T) {
	tests := []struct {
		name      string
		level     string
		wantCanon string
	}{
		{name: "debug", level: "debug", wantCanon: "debug"},
		{name: "info", level: "info", wantCanon: "info"},
		{name: "warn", level: "warn", wantCanon: "warn"},
		{name: "error", level: "error", wantCanon: "error"},
		{name: "unknown falls back to info", level: "bogus", wantCanon: "info"},
		{name: "empty falls back to info", level: "", wantCanon: "info"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			logger, level := logging.New(tc.level)
			require.NotNil(t, logger)
			require.IsType(t, &slog.Logger{}, logger)
			require.NotNil(t, level)
			require.Equal(t, tc.wantCanon, level.String())
		})
	}
}

func TestNewStderrLevels(t *testing.T) {
	allMarkers := []string{"msg=debug-msg", "msg=info-msg", "msg=warn-msg", "msg=error-msg"}
	tests := []struct {
		name  string
		level string
		want  []string
		deny  []string
	}{
		{
			name:  "debug gets all levels",
			level: "debug",
			want:  allMarkers,
		},
		{
			name:  "info hides debug",
			level: "info",
			want:  []string{"msg=info-msg", "msg=warn-msg", "msg=error-msg"},
			deny:  []string{"msg=debug-msg"},
		},
		{
			name:  "warn hides debug and info",
			level: "warn",
			want:  []string{"msg=warn-msg", "msg=error-msg"},
			deny:  []string{"msg=debug-msg", "msg=info-msg"},
		},
		{
			name:  "error hides lower levels",
			level: "error",
			want:  []string{"msg=error-msg"},
			deny:  []string{"msg=debug-msg", "msg=info-msg", "msg=warn-msg"},
		},
		{
			name:  "unknown falls back to info",
			level: "bogus",
			want:  []string{"msg=info-msg", "msg=warn-msg", "msg=error-msg"},
			deny:  []string{"msg=debug-msg"},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			output := captureStderr(t, func() {
				logger, _ := logging.New(tc.level)
				logAllLevels(logger)
			})
			for _, marker := range tc.want {
				require.Contains(t, output, marker)
			}
			for _, marker := range tc.deny {
				require.NotContains(t, output, marker)
			}
		})
	}
}

func TestNewWithFileFanout(t *testing.T) {
	tests := []struct {
		name     string
		level    string
		wantMsgs []string
		denyMsgs []string
	}{
		{
			name:     "debug gets all levels on both sinks",
			level:    "debug",
			wantMsgs: []string{"debug-msg", "info-msg", "warn-msg", "error-msg"},
		},
		{
			name:     "info hides debug on both sinks",
			level:    "info",
			wantMsgs: []string{"info-msg", "warn-msg", "error-msg"},
			denyMsgs: []string{"debug-msg"},
		},
		{
			name:     "warn hides debug and info on both sinks",
			level:    "warn",
			wantMsgs: []string{"warn-msg", "error-msg"},
			denyMsgs: []string{"debug-msg", "info-msg"},
		},
		{
			name:     "error hides lower levels on both sinks",
			level:    "error",
			wantMsgs: []string{"error-msg"},
			denyMsgs: []string{"debug-msg", "info-msg", "warn-msg"},
		},
		{
			name:     "unknown falls back to info on both sinks",
			level:    "bogus",
			wantMsgs: []string{"info-msg", "warn-msg", "error-msg"},
			denyMsgs: []string{"debug-msg"},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "nested", "lily.log")
			var (
				logger *slog.Logger
				closer io.Closer
				err    error
			)
			output := captureStderr(t, func() {
				logger, _, closer, err = logging.NewWithFile(tc.level, path)
				require.NoError(t, err)
				require.NotNil(t, closer)
				logAllLevels(logger)
			})
			require.NoError(t, closer.Close())

			records := readJSONRecords(t, path)
			fileMsgs := recordMessages(records)
			fileMarkers := strings.Join(fileMsgs, " ")
			stderrMarkers := output
			for _, msg := range tc.wantMsgs {
				require.Contains(t, fileMarkers, msg)
				require.Contains(t, stderrMarkers, "msg="+msg)
			}
			for _, msg := range tc.denyMsgs {
				require.NotContains(t, fileMarkers, msg)
				require.NotContains(t, stderrMarkers, "msg="+msg)
			}
		})
	}
}

func TestNewWithFileWritesJSONLines(t *testing.T) {
	path := filepath.Join(t.TempDir(), "lily.log")
	logger, level, closer, err := logging.NewWithFile("debug", path)
	require.NoError(t, err)
	require.Equal(t, "debug", level.String())

	before := time.Now().Add(-time.Second)
	logger.Info("first", "count", 2)
	logger.Warn("second\nwith newline", "flag", true)
	require.NoError(t, closer.Close())
	after := time.Now().Add(time.Second)

	content := readLogFile(t, path)
	require.True(t, strings.HasSuffix(content, "\n"))
	records := readJSONRecords(t, path)
	require.Len(t, records, 2)

	first := records[0]
	require.Equal(t, "first", first["msg"])
	require.Equal(t, "INFO", first["level"])
	require.NotContains(t, first, "source")
	require.EqualValues(t, 2, first["count"])
	rawTime, ok := first["time"].(string)
	require.True(t, ok)
	parsed, err := time.Parse(time.RFC3339Nano, rawTime)
	require.NoError(t, err)
	require.True(t, parsed.After(before) && parsed.Before(after))

	second := records[1]
	require.Equal(t, "second\nwith newline", second["msg"])
	require.Equal(t, "WARN", second["level"])
	require.Equal(t, true, second["flag"])
}

func TestNewWithFileStderrStaysText(t *testing.T) {
	path := filepath.Join(t.TempDir(), "lily.log")
	var (
		logger *slog.Logger
		closer io.Closer
		err    error
	)
	output := captureStderr(t, func() {
		logger, _, closer, err = logging.NewWithFile("info", path)
		require.NoError(t, err)
		logger.Info("text-msg", "k", "v")
	})
	require.NoError(t, closer.Close())

	require.Contains(t, output, "msg=text-msg")
	require.Contains(t, output, "level=INFO")
	require.Contains(t, output, "k=v")
	require.NotContains(t, output, `"msg"`)

	records := readJSONRecords(t, path)
	require.Len(t, records, 1)
	require.Equal(t, "text-msg", records[0]["msg"])
	require.Equal(t, "v", records[0]["k"])
}

func TestLevelHandleSharedLive(t *testing.T) {
	path := filepath.Join(t.TempDir(), "lily.log")
	var (
		logger *slog.Logger
		level  *logging.Level
		closer io.Closer
		err    error
	)
	output := captureStderr(t, func() {
		logger, level, closer, err = logging.NewWithFile("debug", path)
		require.NoError(t, err)
		logger.Debug("before-debug")
		require.NoError(t, level.Set("WARNING"))
		require.Equal(t, "warn", level.String())
		logAllLevels(logger)
		require.NoError(t, closer.Close())
	})

	require.Contains(t, output, "msg=before-debug")
	require.Contains(t, output, "msg=warn-msg")
	require.Contains(t, output, "msg=error-msg")
	require.NotContains(t, output, "msg=debug-msg")
	require.NotContains(t, output, "msg=info-msg")

	msgs := recordMessages(readJSONRecords(t, path))
	require.Contains(t, msgs, "before-debug")
	require.Contains(t, msgs, "warn-msg")
	require.Contains(t, msgs, "error-msg")
	require.NotContains(t, msgs, "debug-msg")
	require.NotContains(t, msgs, "info-msg")
}

func TestLevelSetterAcceptsCanonicalForms(t *testing.T) {
	tests := []struct {
		input string
		want  string
	}{
		{input: "debug", want: "debug"},
		{input: "INFO", want: "info"},
		{input: "Warning", want: "warn"},
		{input: "  error  ", want: "error"},
	}
	for _, tc := range tests {
		t.Run(tc.input, func(t *testing.T) {
			_, level := logging.New("info")
			require.NoError(t, level.Set(tc.input))
			require.Equal(t, tc.want, level.String())
		})
	}
}

func TestLevelSetterRejectsInvalidAndLeavesLevelUnchanged(t *testing.T) {
	path := filepath.Join(t.TempDir(), "lily.log")
	logger, level, closer, err := logging.NewWithFile("debug", path)
	require.NoError(t, err)

	for _, bad := range []string{"", "bogus", "trace", "warning2"} {
		err := level.Set(bad)
		require.ErrorIs(t, err, logging.ErrInvalidLevel)
		require.Equal(t, "debug", level.String())
	}
	logger.Debug("still-debug")
	require.NoError(t, closer.Close())
	require.Contains(t, recordMessages(readJSONRecords(t, path)), "still-debug")
}

func TestNewWithFileAppendsAcrossReopen(t *testing.T) {
	path := filepath.Join(t.TempDir(), "lily.log")

	first, _, firstCloser, err := logging.NewWithFile("debug", path)
	require.NoError(t, err)
	first.Debug("first-run-msg")
	require.NoError(t, firstCloser.Close())

	second, _, secondCloser, err := logging.NewWithFile("debug", path)
	require.NoError(t, err)
	second.Debug("second-run-msg")
	require.NoError(t, secondCloser.Close())

	content := readLogFile(t, path)
	require.Contains(t, content, `"msg":"first-run-msg"`)
	require.Contains(t, content, `"msg":"second-run-msg"`)
	require.Less(t, strings.Index(content, "first-run-msg"), strings.Index(content, "second-run-msg"))
	_, statErr := os.Stat(path + ".1")
	require.ErrorIs(t, statErr, os.ErrNotExist)
}

func TestNewWithFileRotatesAtOpen(t *testing.T) {
	const maxBytes = int64(1024)
	tests := []struct {
		name        string
		size        int
		wantRotated bool
	}{
		{name: "below cap keeps existing file", size: 512},
		{name: "at cap rotates", size: int(maxBytes), wantRotated: true},
		{name: "above cap rotates", size: int(maxBytes) + 1, wantRotated: true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "lily.log")
			existing := strings.Repeat("o", tc.size)
			require.NoError(t, os.WriteFile(path, []byte(existing), 0o600))

			logger, _, closer, err := logging.NewWithFile(
				"debug",
				path,
				logging.WithMaxFileSize(maxBytes),
			)
			require.NoError(t, err)
			logger.Debug("fresh-msg")
			require.NoError(t, closer.Close())

			current := readLogFile(t, path)
			require.Contains(t, current, `"msg":"fresh-msg"`)
			if tc.wantRotated {
				require.Equal(t, existing, readLogFile(t, path+".1"))
				require.False(t, strings.HasPrefix(current, existing))
				return
			}
			require.True(t, strings.HasPrefix(current, existing))
			_, statErr := os.Stat(path + ".1")
			require.ErrorIs(t, statErr, os.ErrNotExist)
		})
	}
}

func TestNewWithFileRotatesMidRun(t *testing.T) {
	const maxBytes = int64(256)
	path := filepath.Join(t.TempDir(), "lily.log")
	logger, _, closer, err := logging.NewWithFile(
		"debug",
		path,
		logging.WithMaxFileSize(maxBytes),
	)
	require.NoError(t, err)
	payload := strings.Repeat("x", 32)
	for i := range 20 {
		logger.Debug(fmt.Sprintf("record-%02d", i), "payload", payload)
	}
	require.NoError(t, closer.Close())

	currentInfo, err := os.Stat(path)
	require.NoError(t, err)
	require.LessOrEqual(t, currentInfo.Size(), maxBytes)
	backupInfo, err := os.Stat(path + ".1")
	require.NoError(t, err)
	require.LessOrEqual(t, backupInfo.Size(), maxBytes)

	current := readLogFile(t, path)
	backup := readLogFile(t, path+".1")
	require.Contains(t, current, `"msg":"record-19"`)
	require.NotContains(t, current, `"msg":"record-00"`)
	require.NotContains(t, backup, `"msg":"record-00"`)
	_, statErr := os.Stat(path + ".2")
	require.ErrorIs(t, statErr, os.ErrNotExist)
}

func TestNewWithFileWritesOversizedRecord(t *testing.T) {
	const maxBytes = int64(512)
	path := filepath.Join(t.TempDir(), "lily.log")
	logger, _, closer, err := logging.NewWithFile(
		"debug",
		path,
		logging.WithMaxFileSize(maxBytes),
	)
	require.NoError(t, err)

	largePayload := strings.Repeat("b", 1024)
	logger.Debug("small-msg")
	logger.Debug("big-msg", "payload", largePayload)
	require.NoError(t, closer.Close())

	current := readLogFile(t, path)
	require.Contains(t, current, `"msg":"big-msg"`)
	require.Contains(t, current, largePayload)
	require.NotContains(t, current, `"msg":"small-msg"`)
	require.Contains(t, readLogFile(t, path+".1"), `"msg":"small-msg"`)
	require.Greater(t, len(current), int(maxBytes))
}

func TestNewWithFileRotationErrorDoesNotPanic(t *testing.T) {
	path := filepath.Join(t.TempDir(), "lily.log")
	require.NoError(t, os.MkdirAll(filepath.Join(path+".1", "blocked"), 0o755))

	logger, _, closer, err := logging.NewWithFile(
		"debug",
		path,
		logging.WithMaxFileSize(128),
	)
	require.NoError(t, err)
	require.NotNil(t, closer)

	require.NotPanics(t, func() {
		logger.Debug("small-msg")
		logger.Debug("large-msg", "payload", strings.Repeat("z", 256))
	})
	require.NoError(t, closer.Close())
	require.Contains(t, readLogFile(t, path), `"msg":"large-msg"`)
}

func TestNewWithFileOpenFailureFallsBackToStderr(t *testing.T) {
	dir := t.TempDir()
	blocker := filepath.Join(dir, "blocker")
	require.NoError(t, os.WriteFile(blocker, []byte("not a directory"), 0o600))
	path := filepath.Join(blocker, "lily.log")

	var (
		logger *slog.Logger
		level  *logging.Level
		closer io.Closer
		err    error
	)
	output := captureStderr(t, func() {
		logger, level, closer, err = logging.NewWithFile("info", path)
		require.Error(t, err)
		require.Nil(t, closer)
		require.NotNil(t, logger)
		require.NotNil(t, level)
		logger.Info("fallback-stderr-msg")
		logger.Debug("hidden-debug-msg")
		require.NoError(t, level.Set("error"))
		require.Equal(t, "error", level.String())
		logger.Warn("hidden-warn-msg")
		logger.Error("visible-error-msg")
	})
	require.Contains(t, output, "msg=fallback-stderr-msg")
	require.NotContains(t, output, "msg=hidden-debug-msg")
	require.NotContains(t, output, "msg=hidden-warn-msg")
	require.Contains(t, output, "msg=visible-error-msg")
}

func TestNewWithFileCloseIsIdempotent(t *testing.T) {
	path := filepath.Join(t.TempDir(), "lily.log")
	logger, _, closer, err := logging.NewWithFile("debug", path)
	require.NoError(t, err)
	logger.Debug("before-close-msg")
	require.NoError(t, closer.Close())
	require.NoError(t, closer.Close())

	require.NotPanics(t, func() {
		logger.Debug("after-close-msg")
	})
	content := readLogFile(t, path)
	require.Contains(t, content, `"msg":"before-close-msg"`)
	require.NotContains(t, content, `"msg":"after-close-msg"`)
}

func TestNewWithFileWithAttrsAndGroup(t *testing.T) {
	path := filepath.Join(t.TempDir(), "lily.log")
	logger, _, closer, err := logging.NewWithFile("debug", path)
	require.NoError(t, err)
	logger.With("attr", "value").WithGroup("grp").Debug("grouped-msg", "inner", "x")
	require.NoError(t, closer.Close())

	content := readLogFile(t, path)
	require.Contains(t, content, `"msg":"grouped-msg"`)
	require.Contains(t, content, `"attr":"value"`)
	require.Contains(t, content, `"grp":{"inner":"x"}`)
}

func TestNewWithFileConcurrentWrites(t *testing.T) {
	const (
		workers       = 8
		perWorker     = 100
		maxBytes      = int64(1 << 20)
		expectedLines = workers * perWorker
	)
	path := filepath.Join(t.TempDir(), "lily.log")
	logger, _, closer, err := logging.NewWithFile(
		"debug",
		path,
		logging.WithMaxFileSize(maxBytes),
	)
	require.NoError(t, err)

	var wg sync.WaitGroup
	for worker := range workers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for record := range perWorker {
				logger.With("worker", worker).
					Debug(fmt.Sprintf("concurrent-%02d-%02d", worker, record))
			}
		}()
	}
	wg.Wait()
	require.NoError(t, closer.Close())

	records := readJSONRecords(t, path)
	require.Len(t, records, expectedLines)
	count := 0
	for _, record := range records {
		if strings.HasPrefix(fmt.Sprint(record["msg"]), "concurrent-") {
			count++
		}
	}
	require.Equal(t, expectedLines, count)
}
