package config

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/stretchr/testify/require"
)

func writeConfig(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "config.json")
	require.NoError(t, os.WriteFile(path, []byte(content), 0o600))
	return path
}

func TestLoadScalarConfig(t *testing.T) {
	content := `{
	  "dbPath": "C:\\custom\\lily.db",
	  "logLevel": "debug"
	}`
	cfg, err := load(writeConfig(t, content), "", nil)
	require.NoError(t, err)
	require.Equal(t, "C:\\custom\\lily.db", cfg.DBPath)
	require.Equal(t, "debug", cfg.LogLevel)
}

func TestLoadMissingFile(t *testing.T) {
	cfg, err := load(filepath.Join(t.TempDir(), "absent.json"), "", nil)
	require.NoError(t, err)
	require.NotEmpty(t, cfg.DBPath)
	require.Equal(t, "debug", cfg.LogLevel)
	require.Equal(t, LogLevelSourceDefault, cfg.LogLevelSource)
}

func TestLoadLegacyFileIgnored(t *testing.T) {
	content := `{
	  "engines": {
	    "llm": [
	      {
	        "id": "openai-main",
	        "engine": "openai",
	        "type": "llm",
	        "endpoint": "https://api.example.com/v1",
	        "model": "test-model",
	        "secret_ref": "OPENAI_API_KEY",
	        "params": {}
	      }
	    ],
	    "stt": [],
	    "tts": [
	      {
	        "id": "omnivoice-local",
	        "engine": "omnivoice",
	        "type": "tts",
	        "endpoint": "http://127.0.0.1:8080",
	        "params": {"instructions": "mita", "language": "ru"}
	      }
	    ]
	  },
	  "arbiterProfileId": "openai-main",
	  "unknownKey": {"nested": [1, 2, 3]},
	  "dbPath": "C:\\legacy\\lily.db",
	  "logLevel": "warn"
	}`
	cfg, err := load(writeConfig(t, content), "", nil)
	require.NoError(t, err)
	require.Equal(t, "C:\\legacy\\lily.db", cfg.DBPath)
	require.Equal(t, "warn", cfg.LogLevel)
}

func TestLoadBrokenJSON(t *testing.T) {
	_, err := load(writeConfig(t, `{"dbPath": `), "", nil)
	require.Error(t, err)
	require.Contains(t, err.Error(), "load")
}

func TestLoadEnvOverrides(t *testing.T) {
	content := `{"dbPath": "from-file.db", "logLevel": "info"}`
	environ := []string{
		"LILY_DB_PATH=from-env.db",
		"LILY_LOG_LEVEL=warn",
		"UNRELATED=value",
	}
	cfg, err := load(writeConfig(t, content), "", environ)
	require.NoError(t, err)
	require.Equal(t, "from-env.db", cfg.DBPath)
	require.Equal(t, "warn", cfg.LogLevel)
}

func TestLoadEnvOnly(t *testing.T) {
	environ := []string{"LILY_DB_PATH=env-only.db"}
	cfg, err := load(filepath.Join(t.TempDir(), "absent.json"), "", environ)
	require.NoError(t, err)
	require.Equal(t, "env-only.db", cfg.DBPath)
}

func TestLogFilePath(t *testing.T) {
	t.Setenv("APPDATA", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	path, err := LogFilePath()
	require.NoError(t, err)
	dir, err := DefaultConfigDir()
	require.NoError(t, err)
	require.Equal(t, filepath.Join(dir, "lily.log"), path)
}

func TestDefaultDBPath(t *testing.T) {
	t.Setenv("APPDATA", t.TempDir())
	cfg, err := load(filepath.Join(t.TempDir(), "absent.json"), "", nil)
	require.NoError(t, err)
	require.Equal(t, DefaultDBFileName, filepath.Base(cfg.DBPath))
	require.NotEqual(t, "lily.db", filepath.Base(cfg.DBPath))
}

func TestLegacyDefaultConfigDBPathRedirectsSibling(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("APPDATA", dir)
	legacy := filepath.Join(dir, "Lily", "lily.db")
	content := `{"dbPath": "` + strings.ReplaceAll(legacy, `\`, `\\`) + `"}`
	cfg, err := load(writeConfig(t, content), "", nil)
	require.NoError(t, err)
	require.Equal(t, filepath.Join(dir, "Lily", DefaultDBFileName), cfg.DBPath)
}

func TestLegacyEnvDBPathRejected(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("APPDATA", dir)
	legacy := filepath.Join(dir, "Lily", "lily.db")
	_, err := load(
		filepath.Join(t.TempDir(), "absent.json"),
		"",
		[]string{"LILY_DB_PATH=" + legacy},
	)
	require.ErrorIs(t, err, ErrLegacyDBPath)
}

func TestLoadEnvFileOverrides(t *testing.T) {
	dir := t.TempDir()
	envFile := filepath.Join(dir, ".env")
	require.NoError(t, os.WriteFile(envFile, []byte("LILY_DB_PATH=envfile.db\nLILY_LOG_LEVEL=warn\n"), 0o600))

	cfg, err := load(filepath.Join(dir, "absent.json"), envFile, nil)
	require.NoError(t, err)
	require.Equal(t, "envfile.db", cfg.DBPath)
	require.Equal(t, "warn", cfg.LogLevel)
}

func TestLoadJSONBeatenByEnvFile(t *testing.T) {
	dir := t.TempDir()
	envFile := filepath.Join(dir, ".env")
	require.NoError(t, os.WriteFile(envFile, []byte("LILY_DB_PATH=envfile.db\n"), 0o600))
	content := `{"dbPath": "from-file.db"}`

	cfg, err := load(writeConfig(t, content), envFile, nil)
	require.NoError(t, err)
	require.Equal(t, "envfile.db", cfg.DBPath)
}

func TestLoadProcessEnvBeatsEnvFile(t *testing.T) {
	dir := t.TempDir()
	envFile := filepath.Join(dir, ".env")
	require.NoError(t, os.WriteFile(envFile, []byte("LILY_DB_PATH=envfile.db\nLILY_LOG_LEVEL=warn\n"), 0o600))

	cfg, err := load(
		filepath.Join(dir, "absent.json"),
		envFile,
		[]string{"LILY_DB_PATH=processEnv.db"},
	)
	require.NoError(t, err)
	require.Equal(t, "processEnv.db", cfg.DBPath)
	require.Equal(t, "warn", cfg.LogLevel)
}

func TestLoadMissingEnvFile(t *testing.T) {
	cfg, err := load(
		filepath.Join(t.TempDir(), "absent.json"),
		filepath.Join(t.TempDir(), "absent.env"),
		nil,
	)
	require.NoError(t, err)
	require.NotEmpty(t, cfg.DBPath)
}

func TestLoadEnvFileUnknownKeysIgnored(t *testing.T) {
	dir := t.TempDir()
	envFile := filepath.Join(dir, ".env")
	require.NoError(t, os.WriteFile(envFile, []byte("OPENAI_API_KEY=secret\nLILY_DB_PATH=envfile.db\n"), 0o600))

	cfg, err := load(filepath.Join(dir, "absent.json"), envFile, nil)
	require.NoError(t, err)
	require.Equal(t, "envfile.db", cfg.DBPath)
}

func TestLoadLogLevelSource(t *testing.T) {
	tests := []struct {
		name      string
		cfg       string
		envFile   string
		environ   []string
		wantLevel string
		wantSrc   string
	}{
		{
			name:      "config only",
			cfg:       `{"logLevel":"info"}`,
			wantLevel: "info",
			wantSrc:   LogLevelSourceConfig,
		},
		{
			name:      "dotenv only",
			envFile:   "LILY_LOG_LEVEL=warn\n",
			wantLevel: "warn",
			wantSrc:   LogLevelSourceDotEnv,
		},
		{
			name:      "process env only",
			environ:   []string{"LILY_LOG_LEVEL=error"},
			wantLevel: "error",
			wantSrc:   LogLevelSourceEnv,
		},
		{
			name:      "default debug",
			wantLevel: "debug",
			wantSrc:   LogLevelSourceDefault,
		},
		{
			name:      "dotenv beats config",
			cfg:       `{"logLevel":"info"}`,
			envFile:   "LILY_LOG_LEVEL=warn\n",
			wantLevel: "warn",
			wantSrc:   LogLevelSourceDotEnv,
		},
		{
			name:      "process env beats dotenv",
			cfg:       `{"logLevel":"debug"}`,
			envFile:   "LILY_LOG_LEVEL=warn\n",
			environ:   []string{"LILY_LOG_LEVEL=info"},
			wantLevel: "info",
			wantSrc:   LogLevelSourceEnv,
		},
		{
			name:      "config warning canonicalized",
			cfg:       `{"logLevel":"WARNING"}`,
			wantLevel: "warn",
			wantSrc:   LogLevelSourceConfig,
		},
		{
			name:      "unknown value falls back to info keeping source",
			cfg:       `{"logLevel":"bogus"}`,
			wantLevel: "info",
			wantSrc:   LogLevelSourceConfig,
		},
		{
			name:      "empty env ignored",
			cfg:       `{"logLevel":"info"}`,
			environ:   []string{"LILY_LOG_LEVEL=  "},
			wantLevel: "info",
			wantSrc:   LogLevelSourceConfig,
		},
		{
			name:      "empty config value is default",
			cfg:       `{"logLevel":""}`,
			wantLevel: "debug",
			wantSrc:   LogLevelSourceDefault,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			cfgPath := filepath.Join(dir, "config.json")
			if tc.cfg != "" {
				require.NoError(t, os.WriteFile(cfgPath, []byte(tc.cfg), 0o600))
			}
			envFile := filepath.Join(dir, ".env")
			if tc.envFile != "" {
				require.NoError(t, os.WriteFile(envFile, []byte(tc.envFile), 0o600))
			} else {
				envFile = ""
			}
			cfg, err := load(cfgPath, envFile, tc.environ)
			require.NoError(t, err)
			require.Equal(t, tc.wantLevel, cfg.LogLevel)
			require.Equal(t, tc.wantSrc, cfg.LogLevelSource)
		})
	}
}

func TestWriteLogLevelPreservesExistingKeys(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.json")
	original := `{
  "engines": {
    "llm": [
      {"id": "openai-main", "type": "llm", "params": {"keep": true}}
    ],
    "tts": []
  },
  "arbiterProfileId": "openai-main",
  "unknownKey": {"nested": [1, 2, 3], "html": "<tag>"},
  "dbPath": "C:\\legacy\\lily.db",
  "logLevel": "info"
}`
	require.NoError(t, os.WriteFile(path, []byte(original), 0o600))

	require.NoError(t, writeLogLevel(path, "WARNING"))

	data, err := os.ReadFile(path)
	require.NoError(t, err)
	content := string(data)
	require.True(t, strings.HasSuffix(content, "\n"))
	require.Contains(t, content, "\n  \"logLevel\": \"warn\"")
	require.NotContains(t, content, `\u003c`)

	var got map[string]json.RawMessage
	require.NoError(t, json.Unmarshal(data, &got))
	var level string
	require.NoError(t, json.Unmarshal(got["logLevel"], &level))
	require.Equal(t, "warn", level)

	var originalFields map[string]json.RawMessage
	require.NoError(t, json.Unmarshal([]byte(original), &originalFields))
	require.Len(t, got, len(originalFields))
	for key, want := range originalFields {
		if key == "logLevel" {
			continue
		}
		require.Contains(t, got, key)
		require.JSONEq(t, string(want), string(got[key]), "key %s", key)
	}
	require.Contains(t, content, `"arbiterProfileId": "openai-main"`)

	entries, err := os.ReadDir(dir)
	require.NoError(t, err)
	require.Len(t, entries, 1, "no temp files may remain")
	require.Equal(t, "config.json", entries[0].Name())
}

func TestWriteLogLevelCreatesMissingFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "nested", "config.json")

	require.NoError(t, writeLogLevel(path, "info"))
	data, err := os.ReadFile(path)
	require.NoError(t, err)
	require.Equal(t, "{\n  \"logLevel\": \"info\"\n}\n", string(data))

	entries, err := os.ReadDir(filepath.Dir(path))
	require.NoError(t, err)
	require.Len(t, entries, 1)
}

func TestWriteLogLevelRefusesInvalidJSON(t *testing.T) {
	tests := []struct {
		name    string
		content string
	}{
		{name: "truncated object", content: `{"dbPath": `},
		{name: "not an object", content: `["logLevel"]`},
		{name: "null", content: `null`},
		{name: "empty file", content: ``},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, "config.json")
			require.NoError(t, os.WriteFile(path, []byte(tc.content), 0o600))

			err := writeLogLevel(path, "warn")
			require.Error(t, err)

			data, readErr := os.ReadFile(path)
			require.NoError(t, readErr)
			require.Equal(t, tc.content, string(data))

			entries, err := os.ReadDir(dir)
			require.NoError(t, err)
			require.Len(t, entries, 1)
		})
	}
}

func TestWriteLogLevelRejectsInvalidLevel(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.json")
	require.NoError(t, os.WriteFile(path, []byte(`{"logLevel":"debug"}`), 0o600))

	for _, level := range []string{"", "bogus", "trace", "warning2"} {
		err := writeLogLevel(path, level)
		require.ErrorIs(t, err, ErrInvalidLogLevel)
	}
	data, err := os.ReadFile(path)
	require.NoError(t, err)
	require.Equal(t, `{"logLevel":"debug"}`, string(data))

	missing := filepath.Join(dir, "missing.json")
	require.ErrorIs(t, writeLogLevel(missing, "bogus"), ErrInvalidLogLevel)
	_, statErr := os.Stat(missing)
	require.ErrorIs(t, statErr, os.ErrNotExist)
}

func TestWriteLogLevelUsesConfigPathOverride(t *testing.T) {
	path := filepath.Join(t.TempDir(), "custom-config.json")
	t.Setenv("LILY_CONFIG", path)

	require.NoError(t, WriteLogLevel("error"))
	data, err := os.ReadFile(path)
	require.NoError(t, err)
	require.JSONEq(t, `{"logLevel":"error"}`, string(data))

	loaded, err := load(path, "", nil)
	require.NoError(t, err)
	require.Equal(t, "error", loaded.LogLevel)
	require.Equal(t, LogLevelSourceConfig, loaded.LogLevelSource)
}

func TestWriteLogLevelConcurrent(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.json")
	t.Setenv("LILY_CONFIG", path)
	require.NoError(t, os.WriteFile(path, []byte(`{"dbPath":"x.db","logLevel":"info"}`), 0o600))

	levels := []string{"debug", "info", "warn", "error"}
	var wg sync.WaitGroup
	for i := range 16 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_ = WriteLogLevel(levels[i%len(levels)])
		}()
	}
	wg.Wait()

	data, err := os.ReadFile(path)
	require.NoError(t, err)
	var got map[string]json.RawMessage
	require.NoError(t, json.Unmarshal(data, &got))
	require.Contains(t, got, "dbPath")
	var level string
	require.NoError(t, json.Unmarshal(got["logLevel"], &level))
	require.Contains(t, levels, level)

	entries, err := os.ReadDir(dir)
	require.NoError(t, err)
	require.Len(t, entries, 1)
}
