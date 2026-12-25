package config

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"strings"
	"sync"
)

const logLevelKey = "logLevel"

var (
	// ErrInvalidLogLevel reports a level outside debug/info/warn/error.
	ErrInvalidLogLevel = errors.New("config: invalid log level")
	// ErrLogLevelLocked reports that the environment overrides the level.
	ErrLogLevelLocked = errors.New("config: log level is locked by the environment")
)

var writeLogLevelMu sync.Mutex

// canonicalLogLevel normalizes a level to debug, info, warn or error;
// "warning" is accepted as "warn".
func canonicalLogLevel(level string) (string, error) {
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
		return "", fmt.Errorf("%w: %q", ErrInvalidLogLevel, level)
	}
}

// WriteLogLevel sets only the logLevel key in <configDir>/config.json,
// preserving every other key in the file. A missing file is created; invalid
// existing JSON is left untouched and reported as an error.
func WriteLogLevel(level string) error {
	path, err := ConfigFilePath()
	if err != nil {
		return fmt.Errorf("config: resolve config path: %w", err)
	}
	writeLogLevelMu.Lock()
	defer writeLogLevelMu.Unlock()
	return writeLogLevel(path, level)
}

func writeLogLevel(path, level string) error {
	canonical, err := canonicalLogLevel(level)
	if err != nil {
		return err
	}

	raw := map[string]json.RawMessage{}
	data, err := os.ReadFile(path)
	switch {
	case err == nil:
		if err := json.Unmarshal(data, &raw); err != nil {
			return fmt.Errorf("config: parse %s: %w", path, err)
		}
		if raw == nil {
			return fmt.Errorf("config: parse %s: expected JSON object", path)
		}
	case errors.Is(err, fs.ErrNotExist):
		raw = map[string]json.RawMessage{}
	default:
		return fmt.Errorf("config: read %s: %w", path, err)
	}

	encoded, err := json.Marshal(canonical)
	if err != nil {
		return fmt.Errorf("config: encode log level: %w", err)
	}
	raw[logLevelKey] = encoded

	var buf bytes.Buffer
	encoder := json.NewEncoder(&buf)
	encoder.SetEscapeHTML(false)
	encoder.SetIndent("", "  ")
	if err := encoder.Encode(raw); err != nil {
		return fmt.Errorf("config: encode %s: %w", path, err)
	}
	if err := writeFileAtomic(path, buf.Bytes()); err != nil {
		return fmt.Errorf("config: write %s: %w", path, err)
	}
	return nil
}
