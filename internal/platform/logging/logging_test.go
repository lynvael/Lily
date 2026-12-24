package logging_test

import (
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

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

func TestNew(t *testing.T) {
	tests := []struct {
		name  string
		level string
	}{
		{name: "debug", level: "debug"},
		{name: "info", level: "info"},
		{name: "warn", level: "warn"},
		{name: "error", level: "error"},
		{name: "unknown falls back to info", level: "bogus"},
		{name: "empty falls back to info", level: ""},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			logger := logging.New(tc.level)
			require.NotNil(t, logger)
			require.IsType(t, &slog.Logger{}, logger)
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
				logAllLevels(logging.New(tc.level))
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
	allMarkers := []string{"msg=debug-msg", "msg=info-msg", "msg=warn-msg", "msg=error-msg"}
	tests := []struct {
		name  string
		level string
		want  []string
		deny  []string
	}{
		{
			name:  "debug gets all levels on both sinks",
			level: "debug",
			want:  allMarkers,
		},
		{
			name:  "info hides debug on stderr but not in file",
			level: "info",
			want:  []string{"msg=info-msg", "msg=warn-msg", "msg=error-msg"},
			deny:  []string{"msg=debug-msg"},
		},
		{
			name:  "warn hides debug and info on stderr",
			level: "warn",
			want:  []string{"msg=warn-msg", "msg=error-msg"},
			deny:  []string{"msg=debug-msg", "msg=info-msg"},
		},
		{
			name:  "error hides lower levels on stderr",
			level: "error",
			want:  []string{"msg=error-msg"},
			deny:  []string{"msg=debug-msg", "msg=info-msg", "msg=warn-msg"},
		},
		{
			name:  "unknown falls back to info on stderr",
			level: "bogus",
			want:  []string{"msg=info-msg", "msg=warn-msg", "msg=error-msg"},
			deny:  []string{"msg=debug-msg"},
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
				logger, closer, err = logging.NewWithFile(tc.level, path)
				require.NoError(t, err)
				require.NotNil(t, closer)
				logAllLevels(logger)
			})
			require.NoError(t, closer.Close())

			content := readLogFile(t, path)
			for _, marker := range allMarkers {
				require.Contains(t, content, marker)
			}
			for _, marker := range tc.want {
				require.Contains(t, output, marker)
			}
			for _, marker := range tc.deny {
				require.NotContains(t, output, marker)
			}
		})
	}
}

func TestNewWithFileAppendsAcrossReopen(t *testing.T) {
	path := filepath.Join(t.TempDir(), "lily.log")

	first, firstCloser, err := logging.NewWithFile("info", path)
	require.NoError(t, err)
	first.Debug("first-run-msg")
	require.NoError(t, firstCloser.Close())

	second, secondCloser, err := logging.NewWithFile("info", path)
	require.NoError(t, err)
	second.Debug("second-run-msg")
	require.NoError(t, secondCloser.Close())

	content := readLogFile(t, path)
	require.Contains(t, content, "msg=first-run-msg")
	require.Contains(t, content, "msg=second-run-msg")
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

			logger, closer, err := logging.NewWithFile(
				"info",
				path,
				logging.WithMaxFileSize(maxBytes),
			)
			require.NoError(t, err)
			logger.Debug("fresh-msg")
			require.NoError(t, closer.Close())

			current := readLogFile(t, path)
			require.Contains(t, current, "msg=fresh-msg")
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
	logger, closer, err := logging.NewWithFile(
		"info",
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
	require.Contains(t, current, "msg=record-19")
	require.NotContains(t, current, "msg=record-00")
	require.NotContains(t, backup, "msg=record-00")
	_, statErr := os.Stat(path + ".2")
	require.ErrorIs(t, statErr, os.ErrNotExist)
}

func TestNewWithFileWritesOversizedRecord(t *testing.T) {
	const maxBytes = int64(512)
	path := filepath.Join(t.TempDir(), "lily.log")
	logger, closer, err := logging.NewWithFile(
		"info",
		path,
		logging.WithMaxFileSize(maxBytes),
	)
	require.NoError(t, err)

	largePayload := strings.Repeat("b", 1024)
	logger.Debug("small-msg")
	logger.Debug("big-msg", "payload", largePayload)
	require.NoError(t, closer.Close())

	current := readLogFile(t, path)
	require.Contains(t, current, "msg=big-msg")
	require.Contains(t, current, largePayload)
	require.NotContains(t, current, "msg=small-msg")
	require.Contains(t, readLogFile(t, path+".1"), "msg=small-msg")
	require.Greater(t, len(current), int(maxBytes))
}

func TestNewWithFileRotationErrorDoesNotPanic(t *testing.T) {
	path := filepath.Join(t.TempDir(), "lily.log")
	require.NoError(t, os.MkdirAll(filepath.Join(path+".1", "blocked"), 0o755))

	logger, closer, err := logging.NewWithFile(
		"info",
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
	require.Contains(t, readLogFile(t, path), "msg=large-msg")
}

func TestNewWithFileOpenFailureFallsBackToStderr(t *testing.T) {
	dir := t.TempDir()
	blocker := filepath.Join(dir, "blocker")
	require.NoError(t, os.WriteFile(blocker, []byte("not a directory"), 0o600))
	path := filepath.Join(blocker, "lily.log")

	var (
		logger *slog.Logger
		closer io.Closer
		err    error
	)
	output := captureStderr(t, func() {
		logger, closer, err = logging.NewWithFile("info", path)
		require.Error(t, err)
		require.Nil(t, closer)
		require.NotNil(t, logger)
		logger.Info("fallback-stderr-msg")
		logger.Debug("hidden-debug-msg")
	})
	require.Contains(t, output, "msg=fallback-stderr-msg")
	require.NotContains(t, output, "msg=hidden-debug-msg")
}

func TestNewWithFileCloseIsIdempotent(t *testing.T) {
	path := filepath.Join(t.TempDir(), "lily.log")
	logger, closer, err := logging.NewWithFile("info", path)
	require.NoError(t, err)
	logger.Debug("before-close-msg")
	require.NoError(t, closer.Close())
	require.NoError(t, closer.Close())

	require.NotPanics(t, func() {
		logger.Debug("after-close-msg")
	})
	content := readLogFile(t, path)
	require.Contains(t, content, "msg=before-close-msg")
	require.NotContains(t, content, "msg=after-close-msg")
}

func TestNewWithFileWithAttrsAndGroup(t *testing.T) {
	path := filepath.Join(t.TempDir(), "lily.log")
	logger, closer, err := logging.NewWithFile("info", path)
	require.NoError(t, err)
	logger.With("attr", "value").WithGroup("grp").Debug("grouped-msg", "inner", "x")
	require.NoError(t, closer.Close())

	content := readLogFile(t, path)
	require.Contains(t, content, "msg=grouped-msg")
	require.Contains(t, content, "attr=value")
	require.Contains(t, content, "grp.inner=x")
}

func TestNewWithFileConcurrentWrites(t *testing.T) {
	const (
		workers       = 8
		perWorker     = 100
		maxBytes      = int64(1 << 20)
		expectedLines = workers * perWorker
	)
	path := filepath.Join(t.TempDir(), "lily.log")
	logger, closer, err := logging.NewWithFile(
		"info",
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

	content := readLogFile(t, path)
	lines := strings.Split(strings.TrimSuffix(content, "\n"), "\n")
	require.Len(t, lines, expectedLines)
	require.Equal(t, expectedLines, strings.Count(content, "msg=concurrent-"))
}
