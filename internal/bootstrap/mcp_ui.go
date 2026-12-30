package bootstrap

import (
	"context"

	"github.com/lynvael/Lily/internal/mcp"
	"github.com/lynvael/Lily/internal/ui"
)

type mcpUIAdapter struct {
	manager *mcp.Manager
}

var _ ui.MCPBackend = (*mcpUIAdapter)(nil)

func newMCPUIAdapter(manager *mcp.Manager) *mcpUIAdapter {
	return &mcpUIAdapter{manager: manager}
}

func (a *mcpUIAdapter) Snapshot(ctx context.Context) (ui.MCPSnapshot, error) {
	snapshot, err := a.manager.Snapshot(ctx)
	if err != nil {
		return ui.MCPSnapshot{}, err
	}
	return toUIMCPSnapshot(snapshot), nil
}

func (a *mcpUIAdapter) Reload(ctx context.Context) (ui.MCPSnapshot, error) {
	snapshot, err := a.manager.Reload(ctx)
	if err != nil {
		return ui.MCPSnapshot{}, err
	}
	return toUIMCPSnapshot(snapshot), nil
}

func (a *mcpUIAdapter) ConfirmTrust(
	ctx context.Context,
	id, fingerprint string,
) (ui.MCPSnapshot, error) {
	snapshot, err := a.manager.ConfirmTrust(ctx, id, fingerprint)
	if err != nil {
		return ui.MCPSnapshot{}, err
	}
	return toUIMCPSnapshot(snapshot), nil
}

func (a *mcpUIAdapter) Reconnect(ctx context.Context, id string) (ui.MCPSnapshot, error) {
	snapshot, err := a.manager.Reconnect(ctx, id)
	if err != nil {
		return ui.MCPSnapshot{}, err
	}
	return toUIMCPSnapshot(snapshot), nil
}

func (a *mcpUIAdapter) SetEnabled(ctx context.Context, enabled bool) (ui.MCPSnapshot, error) {
	snapshot, err := a.manager.SetEnabled(ctx, enabled)
	if err != nil {
		return ui.MCPSnapshot{}, err
	}
	return toUIMCPSnapshot(snapshot), nil
}

func (a *mcpUIAdapter) SetServerEnabled(
	ctx context.Context,
	id string,
	enabled bool,
) (ui.MCPSnapshot, error) {
	snapshot, err := a.manager.SetServerEnabled(ctx, id, enabled)
	if err != nil {
		return ui.MCPSnapshot{}, err
	}
	return toUIMCPSnapshot(snapshot), nil
}

func (a *mcpUIAdapter) SetToolEnabled(
	ctx context.Context,
	toolID string,
	enabled bool,
) (ui.MCPSnapshot, error) {
	snapshot, err := a.manager.SetToolEnabled(ctx, toolID, enabled)
	if err != nil {
		return ui.MCPSnapshot{}, err
	}
	return toUIMCPSnapshot(snapshot), nil
}

func toUIMCPSnapshot(snapshot mcp.Snapshot) ui.MCPSnapshot {
	servers := make([]ui.MCPServer, 0, len(snapshot.Servers))
	for _, server := range snapshot.Servers {
		tools := make([]ui.MCPTool, 0, len(server.Tools))
		for _, tool := range server.Tools {
			tools = append(tools, ui.MCPTool{
				ID:          tool.ID,
				Name:        tool.Name,
				Title:       tool.Title,
				Description: tool.Description,
				Enabled:     tool.Enabled,
				Available:   tool.Available,
			})
		}
		args := append([]string{}, server.Args...)
		envKeys := append([]string{}, server.EnvKeys...)
		headerKeys := append([]string{}, server.HeaderKeys...)
		servers = append(servers, ui.MCPServer{
			ID:          server.ID,
			Type:        server.Type,
			Status:      server.Status,
			Enabled:     server.Enabled,
			Trusted:     server.Trusted,
			Active:      server.Active,
			Fingerprint: server.Fingerprint,
			Description: ui.MCPServerDescription{
				Command:    server.Command,
				Args:       args,
				EnvKeys:    envKeys,
				URL:        server.URL,
				HeaderKeys: headerKeys,
			},
			Tools:       tools,
			Error:       server.Error,
			ConfigError: server.ConfigError,
		})
	}
	return ui.MCPSnapshot{
		GlobalEnabled: snapshot.GlobalEnabled,
		ReloadError:   snapshot.ReloadError,
		Servers:       servers,
	}
}
