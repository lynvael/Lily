package mcpui

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/lynvael/Lily/internal/mcp"
)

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
