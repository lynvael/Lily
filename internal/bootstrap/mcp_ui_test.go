package bootstrap

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/lynvael/Lily/internal/mcp"
	settingsdomain "github.com/lynvael/Lily/internal/settings/domain"
)

func TestSettingsSystemInstructionsSnapshotAndFallback(t *testing.T) {
	base, err := settingsdomain.RestoreAgentConfig(settingsdomain.NewSettings(time.Now()), settingsdomain.AgentConfig{
		MCPEnabled: true,
		Instructions: []settingsdomain.Instruction{
			{ID: "ins_1", Name: "First", Content: "One.", Enabled: true},
			{ID: "ins_2", Name: "Second", Content: "Two.", Enabled: false},
			{ID: "ins_3", Name: "Third", Content: "Three.", Enabled: true},
		},
	})
	require.NoError(t, err)
	store := &fakeSettingsStore{settings: base}
	settingsSvc := newTestSettingsService(t, store)
	provider := &settingsSystemInstructions{settings: settingsSvc}

	// Before the first load the provider falls back to a loaded read.
	got, err := provider.SystemInstructions(context.Background())
	require.NoError(t, err)
	require.Equal(t, []string{"One.", "Three."}, got)

	require.NoError(t, settingsSvc.UpdateInstruction(context.Background(), "ins_2", "Second", "Two.", true))
	got, err = provider.SystemInstructions(context.Background())
	require.NoError(t, err)
	require.Equal(t, []string{"One.", "Two.", "Three."}, got)
}

func TestToUIMCPSnapshotKeepsArraysAndSafeDescription(t *testing.T) {
	uiSnapshot := toUIMCPSnapshot(mcp.Snapshot{
		GlobalEnabled: true,
		Servers: []mcp.ServerView{{
			ID:          "remote",
			Type:        "http",
			Status:      "connected",
			Enabled:     true,
			Trusted:     true,
			Active:      true,
			Fingerprint: "fp",
			URL:         "https://example.com/mcp",
			HeaderKeys:  []string{"Authorization"},
			Tools: []mcp.ToolView{{
				ID: "mcp__remote__echo_12345678", Name: "echo", Enabled: true, Available: true,
			}},
		}},
	})
	require.Len(t, uiSnapshot.Servers, 1)
	server := uiSnapshot.Servers[0]
	require.NotNil(t, server.Description.Args)
	require.NotNil(t, server.Description.EnvKeys)
	require.Equal(t, []string{"Authorization"}, server.Description.HeaderKeys)
	require.Equal(t, []string{"https://example.com/mcp"}, []string{server.Description.URL})
	require.Len(t, server.Tools, 1)
	require.Equal(t, "mcp__remote__echo_12345678", server.Tools[0].ID)
}
