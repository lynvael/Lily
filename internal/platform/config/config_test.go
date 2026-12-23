package config

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/lynvael/Lily/internal/engines"
)

func writeConfig(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "config.json")
	require.NoError(t, os.WriteFile(path, []byte(content), 0o600))
	return path
}

func TestLoadParsesEngines(t *testing.T) {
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
	        "model": "",
	        "secret_ref": "",
	        "params": {"instructions": "mita", "language": "ru"}
	      }
	    ]
	  },
	  "dbPath": "C:\\custom\\lily.db",
	  "logLevel": "debug"
	}`
	cfg, err := load(writeConfig(t, content), "", nil)
	require.NoError(t, err)

	require.Len(t, cfg.LLM, 1)
	require.Equal(t, engines.ProfileID("openai-main"), cfg.LLM[0].ID)
	require.Equal(t, engines.EngineID("openai"), cfg.LLM[0].Engine)
	require.Equal(t, "https://api.example.com/v1", cfg.LLM[0].Endpoint)
	require.Equal(t, "OPENAI_API_KEY", cfg.LLM[0].SecretRef)
	require.Empty(t, cfg.STT)
	require.Len(t, cfg.TTS, 1)
	require.Equal(t, engines.ProfileID("omnivoice-local"), cfg.TTS[0].ID)
	require.JSONEq(t, `{"instructions":"mita","language":"ru"}`, string(cfg.TTS[0].Params))
	require.Equal(t, "C:\\custom\\lily.db", cfg.DBPath)
	require.Equal(t, "debug", cfg.LogLevel)
}

func TestLoadMissingFile(t *testing.T) {
	cfg, err := load(filepath.Join(t.TempDir(), "absent.json"), "", nil)
	require.NoError(t, err)
	require.Empty(t, cfg.LLM)
	require.Empty(t, cfg.STT)
	require.Empty(t, cfg.TTS)
	require.NotEmpty(t, cfg.DBPath)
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

func TestLoadValidation(t *testing.T) {
	tests := []struct {
		name    string
		content string
		wantErr string
	}{
		{
			name:    "duplicate profile id",
			content: `{"engines": {"llm": [{"id": "a", "engine": "openai", "type": "llm"}, {"id": "a", "engine": "openai", "type": "llm"}]}}`,
			wantErr: "duplicate",
		},
		{
			name:    "empty profile id",
			content: `{"engines": {"llm": [{"id": "", "engine": "openai", "type": "llm"}]}}`,
			wantErr: "empty id",
		},
		{
			name:    "empty engine",
			content: `{"engines": {"llm": [{"id": "a", "engine": "", "type": "llm"}]}}`,
			wantErr: "empty engine",
		},
		{
			name:    "type mismatch",
			content: `{"engines": {"llm": [{"id": "a", "engine": "openai", "type": "tts"}]}}`,
			wantErr: "does not match",
		},
		{
			name:    "broken json",
			content: `{"engines": {`,
			wantErr: "load",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, err := load(writeConfig(t, tc.content), "", nil)
			require.Error(t, err)
			require.Contains(t, err.Error(), tc.wantErr)
		})
	}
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
		[]string{"LILY_DB_PATH=procesEnv.db"},
	)
	require.NoError(t, err)
	require.Equal(t, "procesEnv.db", cfg.DBPath)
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

func TestLoadArbiterProfileID(t *testing.T) {
	tests := []struct {
		name    string
		content string
		want    engines.ProfileID
		wantErr string
	}{
		{
			name:    "absent is empty",
			content: `{"engines": {"llm": []}}`,
		},
		{
			name:    "empty is empty",
			content: `{"engines": {"llm": []}, "arbiterProfileId": ""}`,
		},
		{
			name:    "references existing llm profile",
			content: `{"engines": {"llm": [{"id": "fast", "engine": "openai", "type": "llm"}]}, "arbiterProfileId": "fast"}`,
			want:    "fast",
		},
		{
			name:    "unknown profile is an error",
			content: `{"engines": {"llm": [{"id": "main", "engine": "openai", "type": "llm"}]}, "arbiterProfileId": "fast"}`,
			wantErr: "unknown llm profile",
		},
		{
			name:    "invalid type is an error",
			content: `{"engines": {"llm": []}, "arbiterProfileId": ["fast"]}`,
			wantErr: "unmarshal",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			cfg, err := load(writeConfig(t, tc.content), "", nil)
			if tc.wantErr != "" {
				require.Error(t, err)
				require.Contains(t, err.Error(), tc.wantErr)
				return
			}
			require.NoError(t, err)
			require.Equal(t, tc.want, cfg.ArbiterProfileID)
		})
	}
}
