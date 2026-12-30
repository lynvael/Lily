package file_test

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	settingsdomain "github.com/lynvael/Lily/internal/settings/domain"
)

func TestStoreAgentSettingsRoundTrip(t *testing.T) {
	store, path := testStore(t)
	now := time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC)
	settings, err := settingsdomain.RestoreAgentConfig(
		settingsdomain.NewSettings(now),
		settingsdomain.AgentConfig{
			ToolsEnabled: false,
			MCPServers:   map[string]bool{"local": false, "remote": true},
			MCPTools:     map[string]bool{"mcp__local__echo_12345678": false},
			MCPTrust:     map[string]string{"local": "fingerprint-local"},
			Instructions: []settingsdomain.Instruction{
				{ID: "ins_1", Name: "First", Content: "First body", Enabled: true},
				{ID: "ins_2", Name: "Second", Content: "Second body", Enabled: false},
			},
		},
	)
	require.NoError(t, err)
	require.NoError(t, store.Save(context.Background(), settings))

	data, err := os.ReadFile(path)
	require.NoError(t, err)
	var raw map[string]json.RawMessage
	require.NoError(t, json.Unmarshal(data, &raw))
	for _, key := range []string{
		"mcpEnabled", "mcpServerEnabled", "mcpToolEnabled", "mcpTrust", "instructions",
	} {
		require.Contains(t, raw, key)
	}

	loaded, err := store.Load(context.Background())
	require.NoError(t, err)
	require.False(t, loaded.ToolsEnabled())
	require.False(t, loaded.MCPServerEnabled("local"))
	require.True(t, loaded.MCPServerEnabled("remote"))
	require.False(t, loaded.MCPToolEnabled("mcp__local__echo_12345678"))
	require.True(t, loaded.MCPToolEnabled("missing"))
	fp, ok := loaded.MCPTrustFingerprint("local")
	require.True(t, ok)
	require.Equal(t, "fingerprint-local", fp)
	require.Equal(t, []settingsdomain.Instruction{
		{ID: "ins_1", Name: "First", Content: "First body", Enabled: true},
		{ID: "ins_2", Name: "Second", Content: "Second body", Enabled: false},
	}, loaded.Instructions())
}

func TestStoreLegacySettingsDefaultToolsEnabledAndInstructions(t *testing.T) {
	store, path := testStore(t)
	require.NoError(t, os.WriteFile(path, []byte(`{
		"defaultModel": {"llmProfile": "", "systemPrompt": "", "params": {
			"temperature": 0, "topP": 0, "topK": 0, "maxTokens": 0,
			"presencePenalty": 0, "frequencyPenalty": 0
		}},
		"sttProfile": "", "ttsProfile": "", "arbiterProfileId": "",
		"arbiterSystemPrompt": "", "arbiterRetortPrompt": "",
		"playbackVolume": 1, "ttsVoice": "", "bargeIn": true,
		"microphoneEnabled": true, "lilyVoiceEnabled": true,
		"noiseSuppression": true, "noiseSuppressionDb": 15,
		"ttsPhraseLimitRunes": 120, "preserveThinking": true,
		"audioInputDevice": "", "audioOutputDevice": "",
		"updatedAt": 0
	}`), 0o600))

	loaded, err := store.Load(context.Background())
	require.NoError(t, err)
	require.True(t, loaded.ToolsEnabled())
	require.True(t, loaded.MCPServerEnabled("any"))
	require.True(t, loaded.MCPToolEnabled("any"))
	require.Empty(t, loaded.Instructions())
}

func TestStoreRejectsInvalidAgentSettings(t *testing.T) {
	store, path := testStore(t)
	require.NoError(t, os.WriteFile(path, []byte(`{
		"mcpEnabled": true,
		"instructions": [{"id": "1", "name": "", "content": "x", "enabled": true}]
	}`), 0o600))
	_, err := store.Load(context.Background())
	require.ErrorIs(t, err, settingsdomain.ErrInvalidInstruction)
}

func TestStoreExplicitMCPEnabledFalseIsPreserved(t *testing.T) {
	store, path := testStore(t)
	require.NoError(t, os.WriteFile(path, []byte(`{"mcpEnabled": false}`), 0o600))
	loaded, err := store.Load(context.Background())
	require.NoError(t, err)
	require.False(t, loaded.ToolsEnabled())

	require.NoError(t, store.Save(context.Background(), loaded))
	data, err := os.ReadFile(filepath.Clean(path))
	require.NoError(t, err)
	var raw map[string]json.RawMessage
	require.NoError(t, json.Unmarshal(data, &raw))
	require.Equal(t, "false", string(raw["mcpEnabled"]))
}
