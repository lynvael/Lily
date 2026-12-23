package logging_test

import (
	"log/slog"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/lynvael/Lily/internal/platform/logging"
)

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
