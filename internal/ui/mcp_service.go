package ui

import (
	"context"
	"errors"
	"fmt"
	"strings"
)

const (
	// MCPServerStatusInvalid marks an entry with invalid configuration.
	MCPServerStatusInvalid = "invalid"
	// MCPServerStatusUntrusted marks a valid server awaiting trust confirmation.
	MCPServerStatusUntrusted = "untrusted"
	// MCPServerStatusDisabled marks a server disabled by a switch.
	MCPServerStatusDisabled = "disabled"
	// MCPServerStatusConnecting marks a server connecting or listing tools.
	MCPServerStatusConnecting = "connecting"
	// MCPServerStatusConnected marks a connected server with loaded tools.
	MCPServerStatusConnected = "connected"
	// MCPServerStatusError marks a server whose last connection failed.
	MCPServerStatusError = "error"
)

// ErrInvalidMCPRequest reports a malformed MCP management request.
var ErrInvalidMCPRequest = errors.New("ui: invalid MCP request")

// MCPServerDescription is the safe, secret-free description shown for trust
// review. Env and header values are never present; only key names are exposed.
type MCPServerDescription struct {
	Command    string   `json:"command"`
	Args       []string `json:"args"`
	EnvKeys    []string `json:"envKeys"`
	URL        string   `json:"url"`
	HeaderKeys []string `json:"headerKeys"`
}

// MCPTool is one tool advertised by a configured MCP server.
type MCPTool struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Title       string `json:"title,omitempty"`
	Description string `json:"description,omitempty"`
	Enabled     bool   `json:"enabled"`
	Available   bool   `json:"available"`
}

// MCPServer is the UI view of one configured MCP server.
type MCPServer struct {
	ID          string               `json:"id"`
	Type        string               `json:"type"`
	Status      string               `json:"status"`
	Enabled     bool                 `json:"enabled"`
	Trusted     bool                 `json:"trusted"`
	Active      bool                 `json:"active"`
	Fingerprint string               `json:"fingerprint,omitempty"`
	Description MCPServerDescription `json:"description"`
	Tools       []MCPTool            `json:"tools"`
	Error       string               `json:"error,omitempty"`
	ConfigError string               `json:"configError,omitempty"`
}

// MCPSnapshot is the MCP management view: global switch, last reload problem
// and servers sorted by id.
type MCPSnapshot struct {
	GlobalEnabled bool        `json:"globalEnabled"`
	ReloadError   string      `json:"reloadError,omitempty"`
	Servers       []MCPServer `json:"servers"`
}

// MCPBackend is the MCP management API consumed by MCPService.
type MCPBackend interface {
	Snapshot(ctx context.Context) (MCPSnapshot, error)
	Reload(ctx context.Context) (MCPSnapshot, error)
	ConfirmTrust(ctx context.Context, id, fingerprint string) (MCPSnapshot, error)
	Reconnect(ctx context.Context, id string) (MCPSnapshot, error)
	SetEnabled(ctx context.Context, enabled bool) (MCPSnapshot, error)
	SetServerEnabled(ctx context.Context, id string, enabled bool) (MCPSnapshot, error)
	SetToolEnabled(ctx context.Context, toolID string, enabled bool) (MCPSnapshot, error)
}

// MCPService binds MCP configuration, trust, switches and tools to the UI.
type MCPService struct {
	backend MCPBackend
}

func NewMCPService(backend MCPBackend) *MCPService {
	return &MCPService{backend: backend}
}

// GetMCPServers returns the current MCP snapshot with safe descriptions.
func (s *MCPService) GetMCPServers() (MCPSnapshot, error) {
	snapshot, err := s.backend.Snapshot(context.Background())
	if err != nil {
		return MCPSnapshot{}, fmt.Errorf("ui: get MCP servers: %w", err)
	}
	return normalizeMCPSnapshot(snapshot), nil
}

// ReloadMCP reloads only the MCP section of config.json, validates it and
// preserves working servers on invalid input.
func (s *MCPService) ReloadMCP() (MCPSnapshot, error) {
	snapshot, err := s.backend.Reload(context.Background())
	if err != nil {
		return MCPSnapshot{}, fmt.Errorf("ui: reload MCP servers: %w", err)
	}
	return normalizeMCPSnapshot(snapshot), nil
}

// ConfirmMCPTrust confirms the reviewed server version identified by its
// fingerprint; a stale fingerprint is rejected.
func (s *MCPService) ConfirmMCPTrust(id string, fingerprint string) (MCPSnapshot, error) {
	id = strings.TrimSpace(id)
	fingerprint = strings.TrimSpace(fingerprint)
	if id == "" || fingerprint == "" {
		return MCPSnapshot{}, fmt.Errorf("ui: confirm MCP trust: %w: id and fingerprint are required", ErrInvalidMCPRequest)
	}
	snapshot, err := s.backend.ConfirmTrust(context.Background(), id, fingerprint)
	if err != nil {
		return MCPSnapshot{}, fmt.Errorf("ui: confirm MCP trust: %w", err)
	}
	return normalizeMCPSnapshot(snapshot), nil
}

// ReconnectMCP reconnects one trusted, enabled server.
func (s *MCPService) ReconnectMCP(id string) (MCPSnapshot, error) {
	id = strings.TrimSpace(id)
	if id == "" {
		return MCPSnapshot{}, fmt.Errorf("ui: reconnect MCP server: %w: id is required", ErrInvalidMCPRequest)
	}
	snapshot, err := s.backend.Reconnect(context.Background(), id)
	if err != nil {
		return MCPSnapshot{}, fmt.Errorf("ui: reconnect MCP server: %w", err)
	}
	return normalizeMCPSnapshot(snapshot), nil
}

// SetMCPEnabled toggles all MCP servers globally.
func (s *MCPService) SetMCPEnabled(enabled bool) (MCPSnapshot, error) {
	snapshot, err := s.backend.SetEnabled(context.Background(), enabled)
	if err != nil {
		return MCPSnapshot{}, fmt.Errorf("ui: set MCP enabled: %w", err)
	}
	return normalizeMCPSnapshot(snapshot), nil
}

// SetMCPServerEnabled toggles one MCP server.
func (s *MCPService) SetMCPServerEnabled(id string, enabled bool) (MCPSnapshot, error) {
	id = strings.TrimSpace(id)
	if id == "" {
		return MCPSnapshot{}, fmt.Errorf("ui: set MCP server enabled: %w: id is required", ErrInvalidMCPRequest)
	}
	snapshot, err := s.backend.SetServerEnabled(context.Background(), id, enabled)
	if err != nil {
		return MCPSnapshot{}, fmt.Errorf("ui: set MCP server enabled: %w", err)
	}
	return normalizeMCPSnapshot(snapshot), nil
}

// SetMCPToolEnabled toggles one MCP tool by its unique tool id.
func (s *MCPService) SetMCPToolEnabled(toolID string, enabled bool) (MCPSnapshot, error) {
	toolID = strings.TrimSpace(toolID)
	if toolID == "" {
		return MCPSnapshot{}, fmt.Errorf("ui: set MCP tool enabled: %w: tool id is required", ErrInvalidMCPRequest)
	}
	snapshot, err := s.backend.SetToolEnabled(context.Background(), toolID, enabled)
	if err != nil {
		return MCPSnapshot{}, fmt.Errorf("ui: set MCP tool enabled: %w", err)
	}
	return normalizeMCPSnapshot(snapshot), nil
}

func normalizeMCPSnapshot(snapshot MCPSnapshot) MCPSnapshot {
	if snapshot.Servers == nil {
		snapshot.Servers = []MCPServer{}
	}
	for i := range snapshot.Servers {
		server := &snapshot.Servers[i]
		if server.Tools == nil {
			server.Tools = []MCPTool{}
		}
		server.Description = normalizeMCPDescription(server.Description)
	}
	return snapshot
}

func normalizeMCPDescription(description MCPServerDescription) MCPServerDescription {
	if description.Args == nil {
		description.Args = []string{}
	}
	if description.EnvKeys == nil {
		description.EnvKeys = []string{}
	}
	if description.HeaderKeys == nil {
		description.HeaderKeys = []string{}
	}
	return description
}
