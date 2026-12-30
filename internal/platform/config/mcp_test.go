package config

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestLoadMCPServersParsesValidEntries(t *testing.T) {
	path := writeConfig(t, `{
  "logLevel": "debug",
  "mcpServers": {
    "local": {
      "type": "stdio",
      "command": " node ",
      "args": ["server.js", "--flag"],
      "env": {"API_TOKEN": "top-secret-token", "DEBUG": "1"}
    },
    "remote": {
      "type": "http",
      "url": "HTTPS://Example.COM:443/mcp?x=1",
      "headers": {"authorization": "Bearer token-value", "X-Custom": " value "}
    }
  }
}`)

	entries, err := loadMCPServers(path)
	require.NoError(t, err)
	require.Len(t, entries, 2)

	local := entries[0]
	require.Equal(t, "local", local.ID)
	require.NoError(t, local.Err)
	require.NotNil(t, local.Server)
	require.Equal(t, MCPServerStdio, local.Server.Type())
	require.Equal(t, "node", local.Server.Command())
	require.Equal(t, []string{"server.js", "--flag"}, local.Server.Args())
	require.Equal(t, map[string]string{"API_TOKEN": "top-secret-token", "DEBUG": "1"}, local.Server.Env())
	require.Equal(t, []string{"API_TOKEN", "DEBUG"}, local.Server.EnvKeys())
	require.Empty(t, local.Server.Headers())
	require.False(t, containsAny(fmt.Sprint(local.Server), "top-secret-token", "server.js"))
	require.False(t, containsAny(fmt.Sprintf("%#v", local.Server), "top-secret-token"))

	remote := entries[1]
	require.Equal(t, "remote", remote.ID)
	require.NoError(t, remote.Err)
	require.Equal(t, MCPServerHTTP, remote.Server.Type())
	require.Equal(t, "https://example.com/mcp?x=1", remote.Server.URL())
	require.Equal(t, map[string]string{
		"Authorization": "Bearer token-value",
		"X-Custom":      "value",
	}, remote.Server.Headers())
	require.Equal(t, []string{"Authorization", "X-Custom"}, remote.Server.HeaderKeys())
	require.False(t, containsAny(fmt.Sprint(remote.Server), "token-value"))
}

func TestMCPServerFingerprintTracksSecretsNotLogLevel(t *testing.T) {
	base := writeConfig(t, `{
  "logLevel": "debug",
  "mcpServers": {
    "s": {"type": "http", "url": "https://example.com/mcp", "headers": {"Authorization": "Bearer one"}}
  }
}`)
	otherLevel := writeConfig(t, `{
  "logLevel": "error",
  "mcpServers": {
    "s": {"type": "http", "url": "https://example.com/mcp", "headers": {"Authorization": "Bearer one"}}
  }
}`)
	otherHeader := writeConfig(t, `{
  "logLevel": "debug",
  "mcpServers": {
    "s": {"type": "http", "url": "https://example.com/mcp", "headers": {"Authorization": "Bearer two"}}
  }
}`)
	otherCase := writeConfig(t, `{
  "logLevel": "debug",
  "mcpServers": {
    "s": {"type": "http", "url": "https://example.com/mcp", "headers": {"authorization": "Bearer one"}}
  }
}`)
	load := func(path string) string {
		entries, err := loadMCPServers(path)
		require.NoError(t, err)
		require.Len(t, entries, 1)
		require.NoError(t, entries[0].Err)
		return entries[0].Server.Fingerprint()
	}
	baseFP := load(base)
	require.Len(t, baseFP, 64)
	require.Equal(t, baseFP, load(otherLevel))
	require.Equal(t, baseFP, load(otherCase))
	require.NotEqual(t, baseFP, load(otherHeader))
}

func TestLoadMCPServersValidation(t *testing.T) {
	tests := []struct {
		name       string
		content    string
		wantTopErr bool
		wantID     string
		wantErrHas string
	}{
		{
			name:       "https required for remote",
			content:    `{"mcpServers":{"bad":{"type":"http","url":"http://example.com/mcp"}}}`,
			wantID:     "bad",
			wantErrHas: "loopback",
		},
		{
			name:       "http loopback allowed",
			content:    `{"mcpServers":{"ok":{"type":"http","url":"http://127.0.0.1:9000/mcp"}}}`,
			wantID:     "ok",
			wantErrHas: "",
		},
		{
			name:       "ipv6 loopback allowed",
			content:    `{"mcpServers":{"ok":{"type":"http","url":"http://[::1]:9000/mcp"}}}`,
			wantID:     "ok",
			wantErrHas: "",
		},
		{
			name:       "url credentials rejected",
			content:    `{"mcpServers":{"bad":{"type":"http","url":"https://user:pass@example.com/mcp"}}}`,
			wantID:     "bad",
			wantErrHas: "credentials",
		},
		{
			name:       "unsupported type",
			content:    `{"mcpServers":{"bad":{"type":"sse","url":"https://example.com/mcp"}}}`,
			wantID:     "bad",
			wantErrHas: "unsupported type",
		},
		{
			name:       "secretRef field rejected",
			content:    `{"mcpServers":{"bad":{"type":"http","url":"https://example.com/mcp","secretRef":"x"}}}`,
			wantID:     "bad",
			wantErrHas: "invalid server object",
		},
		{
			name:       "oauth field rejected",
			content:    `{"mcpServers":{"bad":{"type":"http","url":"https://example.com/mcp","oauth":{}}}}`,
			wantID:     "bad",
			wantErrHas: "invalid server object",
		},
		{
			name:       "stdio requires command",
			content:    `{"mcpServers":{"bad":{"type":"stdio"}}}`,
			wantID:     "bad",
			wantErrHas: "command",
		},
		{
			name:       "stdio rejects url",
			content:    `{"mcpServers":{"bad":{"type":"stdio","command":"x","url":"https://example.com"}}}`,
			wantID:     "bad",
			wantErrHas: "does not accept",
		},
		{
			name:       "http rejects command",
			content:    `{"mcpServers":{"bad":{"type":"http","url":"https://example.com","command":"x"}}}`,
			wantID:     "bad",
			wantErrHas: "does not accept",
		},
		{
			name:       "env key validated",
			content:    `{"mcpServers":{"bad":{"type":"stdio","command":"x","env":{"BAD-KEY":"v"}}}}`,
			wantID:     "bad",
			wantErrHas: "environment variable",
		},
		{
			name:       "reserved header rejected",
			content:    `{"mcpServers":{"bad":{"type":"http","url":"https://example.com","headers":{"Content-Type":"text/plain"}}}}`,
			wantID:     "bad",
			wantErrHas: "managed",
		},
		{
			name:       "header line break rejected",
			content:    `{"mcpServers":{"bad":{"type":"http","url":"https://example.com","headers":{"X-Test":"a\nb"}}}}`,
			wantID:     "bad",
			wantErrHas: "line break",
		},
		{
			name:       "duplicate canonical header rejected",
			content:    `{"mcpServers":{"bad":{"type":"http","url":"https://example.com","headers":{"X-Test":"a","x-test":"b"}}}}`,
			wantID:     "bad",
			wantErrHas: "more than once",
		},
		{
			name:       "invalid server id",
			content:    `{"mcpServers":{"bad id":{"type":"http","url":"https://example.com"}}}`,
			wantID:     "bad id",
			wantErrHas: "invalid server id",
		},
		{
			name:       "mcpServers wrong type",
			content:    `{"mcpServers":[]}`,
			wantTopErr: true,
		},
		{
			name:       "invalid json",
			content:    `{"mcpServers":`,
			wantTopErr: true,
		},
		{
			name:       "json null top level",
			content:    `null`,
			wantTopErr: true,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			path := writeConfig(t, tc.content)
			entries, err := loadMCPServers(path)
			if tc.wantTopErr {
				require.Error(t, err)
				require.Nil(t, entries)
				return
			}
			require.NoError(t, err)
			require.Len(t, entries, 1)
			require.Equal(t, tc.wantID, entries[0].ID)
			if tc.wantErrHas == "" {
				require.NoError(t, entries[0].Err)
				require.NotNil(t, entries[0].Server)
				return
			}
			require.Error(t, entries[0].Err)
			require.Nil(t, entries[0].Server)
			require.Contains(t, entries[0].Err.Error(), tc.wantErrHas)
		})
	}
}

func TestLoadMCPServersMissingFileIsEmpty(t *testing.T) {
	path := writeConfig(t, `{}`)
	entries, err := loadMCPServers(path)
	require.NoError(t, err)
	require.Empty(t, entries)

	entries, err = loadMCPServers(path + ".missing")
	require.NoError(t, err)
	require.Empty(t, entries)
}

func TestMCPServerValidationErrorsDoNotLeakValues(t *testing.T) {
	tests := []struct {
		name    string
		content string
		secret  string
	}{
		{
			name:    "invalid env key hides value",
			content: `{"mcpServers":{"s":{"type":"stdio","command":"x","env":{"BAD-KEY":"secret-env-value"}}}}`,
			secret:  "secret-env-value",
		},
		{
			name:    "invalid header value hides value",
			content: `{"mcpServers":{"s":{"type":"http","url":"https://example.com/mcp","headers":{"X-Test":"secret-header-value\n"}}}}`,
			secret:  "secret-header-value",
		},
		{
			name:    "invalid url hides query secret",
			content: `{"mcpServers":{"s":{"type":"http","url":"http://example.com/mcp?token=secret-query-value"}}}`,
			secret:  "secret-query-value",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			entries, err := loadMCPServers(writeConfig(t, tc.content))
			require.NoError(t, err)
			require.Len(t, entries, 1)
			require.Error(t, entries[0].Err)
			require.NotContains(t, entries[0].Err.Error(), tc.secret)
		})
	}
}

func TestWriteLogLevelPreservesMCPServersVerbatim(t *testing.T) {
	path := writeConfig(t, `{
  "dbPath": "db",
  "logLevel": "debug",
  "mcpServers": {
    "s": {
      "type": "stdio",
      "command": "node",
      "args": ["server.js"],
      "env": {"SECRET": "value<&>"}
    }
  }
}`)
	require.NoError(t, writeLogLevel(path, "warn"))
	data, err := os.ReadFile(path)
	require.NoError(t, err)

	var got map[string]json.RawMessage
	require.NoError(t, json.Unmarshal(data, &got))
	var servers map[string]json.RawMessage
	require.NoError(t, json.Unmarshal(got["mcpServers"], &servers))
	var server map[string]any
	require.NoError(t, json.Unmarshal(servers["s"], &server))
	require.Equal(t, "stdio", server["type"])
	require.Equal(t, "node", server["command"])
	require.Equal(t, map[string]any{"SECRET": "value<&>"}, server["env"])
	require.NotContains(t, string(data), `\u003c`)

	entries, err := loadMCPServers(path)
	require.NoError(t, err)
	require.Len(t, entries, 1)
	require.NoError(t, entries[0].Err)
}

func containsAny(value string, needles ...string) bool {
	for _, needle := range needles {
		if needle != "" && strings.Contains(value, needle) {
			return true
		}
	}
	return false
}
