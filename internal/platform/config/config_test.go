package config

import (
	"os"
	"path/filepath"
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
	require.Empty(t, cfg.LogLevel)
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
	require.Contains(t, cfg.DBPath, "lily.db")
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
