package logging_test

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/lynvael/Lily/internal/platform/logging"
)

const wailsHandlingRequest = "[AssetFileServerFS] Handling request"

func decodeBufferRecords(t *testing.T, buf *bytes.Buffer) []map[string]any {
	t.Helper()
	content := strings.TrimSpace(buf.String())
	if content == "" {
		return []map[string]any{}
	}
	records := []map[string]any{}
	for _, line := range strings.Split(content, "\n") {
		var record map[string]any
		require.NoErrorf(t, json.Unmarshal([]byte(line), &record), "invalid JSON line %q", line)
		records = append(records, record)
	}
	return records
}

func newJSONBufferLogger(buf *bytes.Buffer, options *slog.HandlerOptions) *slog.Logger {
	if options == nil {
		options = &slog.HandlerOptions{Level: slog.LevelDebug}
	}
	return slog.New(slog.NewJSONHandler(buf, options))
}

func TestExcludeMessages(t *testing.T) {
	tests := []struct {
		name       string
		emit       func(logger *slog.Logger)
		wantLogged bool
	}{
		{
			name: "wails asset request info dropped",
			emit: func(logger *slog.Logger) {
				logger.InfoContext(
					context.Background(),
					wailsHandlingRequest,
					"url", "/x",
					"file", "index.html",
				)
			},
			wantLogged: false,
		},
		{
			name: "exact message dropped at warn level",
			emit: func(logger *slog.Logger) {
				logger.Warn(wailsHandlingRequest)
			},
			wantLogged: false,
		},
		{
			name: "exact message dropped at error level",
			emit: func(logger *slog.Logger) {
				logger.Error(wailsHandlingRequest)
			},
			wantLogged: false,
		},
		{
			name: "other asset message kept",
			emit: func(logger *slog.Logger) {
				logger.Info("[AssetFileServerFS] Something else", "url", "/x")
			},
			wantLogged: true,
		},
		{
			name: "near match with trailing space kept",
			emit: func(logger *slog.Logger) {
				logger.Info(wailsHandlingRequest + " ")
			},
			wantLogged: true,
		},
		{
			name: "wails error kept",
			emit: func(logger *slog.Logger) {
				logger.Error("[AssetFileServerFS] Error loading request", "url", "/x")
			},
			wantLogged: true,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var buf bytes.Buffer
			logger := logging.ExcludeMessages(
				newJSONBufferLogger(&buf, nil),
				wailsHandlingRequest,
			)
			tc.emit(logger)
			records := decodeBufferRecords(t, &buf)
			if !tc.wantLogged {
				require.Empty(t, records)
				return
			}
			require.Len(t, records, 1)
		})
	}
}

func TestExcludeMessagesKeepsOtherMessagesAtAllLevels(t *testing.T) {
	var buf bytes.Buffer
	logger := logging.ExcludeMessages(
		newJSONBufferLogger(&buf, nil),
		wailsHandlingRequest,
	)
	logger.Debug("debug-msg")
	logger.Info("info-msg")
	logger.Warn("warn-msg")
	logger.Error("error-msg")
	logger.InfoContext(context.Background(), wailsHandlingRequest, "url", "/asset.js")

	records := decodeBufferRecords(t, &buf)
	require.Len(t, records, 4)
	require.Equal(t, []string{"debug-msg", "info-msg", "warn-msg", "error-msg"}, recordMessages(records))
}

func TestExcludeMessagesPreservesAttrsAndGroups(t *testing.T) {
	var buf bytes.Buffer
	logger := logging.ExcludeMessages(
		newJSONBufferLogger(&buf, nil),
		wailsHandlingRequest,
	)
	derived := logger.With("attr", "value").WithGroup("grp")
	derived.InfoContext(context.Background(), wailsHandlingRequest, "url", "/x")
	derived.Info("kept-msg", "inner", "x")

	records := decodeBufferRecords(t, &buf)
	require.Len(t, records, 1)
	require.Equal(t, "kept-msg", records[0]["msg"])
	require.Equal(t, "value", records[0]["attr"])
	group, ok := records[0]["grp"].(map[string]any)
	require.True(t, ok)
	require.Equal(t, "x", group["inner"])
}

func TestExcludeMessagesDelegatesLevelControl(t *testing.T) {
	var buf bytes.Buffer
	levelVar := new(slog.LevelVar)
	levelVar.Set(slog.LevelInfo)
	handler := slog.NewJSONHandler(&buf, &slog.HandlerOptions{Level: levelVar})
	logger := logging.ExcludeMessages(slog.New(handler), wailsHandlingRequest)

	logger.Debug("hidden-debug")
	logger.Info("kept-info")
	levelVar.Set(slog.LevelWarn)
	logger.Info("hidden-after-level-change")
	logger.Warn("kept-warn")

	records := decodeBufferRecords(t, &buf)
	require.Equal(t, []string{"kept-info", "kept-warn"}, recordMessages(records))
}

func TestExcludeMessagesOnFanoutLogger(t *testing.T) {
	path := filepath.Join(t.TempDir(), "lily.log")
	output := captureStderr(t, func() {
		logger, _, closer, err := logging.NewWithFile("debug", path)
		require.NoError(t, err)
		filtered := logging.ExcludeMessages(logger, wailsHandlingRequest)
		filtered.InfoContext(context.Background(), wailsHandlingRequest, "url", "/x", "file", "index.html")
		filtered.Info("kept-filtered", "url", "/asset.js")
		logger.Info("kept-plain")
		require.NoError(t, closer.Close())
	})

	require.Contains(t, output, "msg=kept-filtered")
	require.Contains(t, output, "msg=kept-plain")
	require.NotContains(t, output, "Handling request")

	records := readJSONRecords(t, path)
	require.Equal(t, []string{"kept-filtered", "kept-plain"}, recordMessages(records))
}

func TestExcludeMessagesNilAndEmpty(t *testing.T) {
	require.Nil(t, logging.ExcludeMessages(nil, wailsHandlingRequest))

	base, _ := logging.New("info")
	require.Same(t, base, logging.ExcludeMessages(base))
}
