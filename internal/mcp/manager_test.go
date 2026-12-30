package mcp

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/require"

	settingsdomain "github.com/lynvael/Lily/internal/settings/domain"
)

type testMCPSettings struct {
	mu              sync.Mutex
	access          settingsdomain.ToolsAccess
	prefs           settingsdomain.MCPPreferences
	loaded          bool
	deleteTrustErr  error
	deleteAttempts  int
	setTrustEntered chan struct{}
	setTrustRelease chan struct{}
}

func newTestMCPSettings() *testMCPSettings {
	return &testMCPSettings{
		access: settingsdomain.ToolsAccess{Enabled: true},
		prefs: settingsdomain.MCPPreferences{
			Servers: map[string]bool{},
			Tools:   map[string]bool{},
			Trust:   map[string]string{},
		},
		loaded: true,
	}
}

func cloneTestMCPPrefs(prefs settingsdomain.MCPPreferences) settingsdomain.MCPPreferences {
	out := settingsdomain.MCPPreferences{
		Servers: map[string]bool{},
		Tools:   map[string]bool{},
		Trust:   map[string]string{},
	}
	for k, v := range prefs.Servers {
		out.Servers[k] = v
	}
	for k, v := range prefs.Tools {
		out.Tools[k] = v
	}
	for k, v := range prefs.Trust {
		out.Trust[k] = v
	}
	return out
}

func (s *testMCPSettings) ToolsAccessSnapshot() (settingsdomain.ToolsAccess, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.loaded {
		return settingsdomain.ToolsAccess{}, false
	}
	return s.access, true
}

func (s *testMCPSettings) MCPPreferencesSnapshot() (settingsdomain.MCPPreferences, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.loaded {
		return settingsdomain.MCPPreferences{}, false
	}
	return cloneTestMCPPrefs(s.prefs), true
}

func (s *testMCPSettings) setToolsEnabled(enabled bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.access.Enabled != enabled {
		s.access.Generation++
	}
	s.access.Enabled = enabled
}

func (s *testMCPSettings) UpdateToolsEnabled(_ context.Context, enabled bool) error {
	s.setToolsEnabled(enabled)
	return nil
}

func (s *testMCPSettings) SetMCPServerEnabled(_ context.Context, id string, enabled bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.prefs.Servers[id] = enabled
	return nil
}

func (s *testMCPSettings) SetMCPToolEnabled(_ context.Context, toolID string, enabled bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.prefs.Tools[toolID] = enabled
	return nil
}

func (s *testMCPSettings) SetMCPTrust(_ context.Context, id, fingerprint string) error {
	s.mu.Lock()
	entered, release := s.setTrustEntered, s.setTrustRelease
	s.mu.Unlock()
	if entered != nil {
		close(entered)
		<-release
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.prefs.Trust[id] = fingerprint
	return nil
}

func (s *testMCPSettings) DeleteMCPTrust(_ context.Context, id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.deleteAttempts++
	if s.deleteTrustErr != nil {
		return s.deleteTrustErr
	}
	delete(s.prefs.Trust, id)
	return nil
}

func (s *testMCPSettings) setDeleteTrustError(err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.deleteTrustErr = err
}

func (s *testMCPSettings) trustSnapshot() map[string]string {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := map[string]string{}
	for k, v := range s.prefs.Trust {
		out[k] = v
	}
	return out
}

type testMCPHTTPTrace struct {
	mu       sync.Mutex
	requests int
	headers  []http.Header
}

func (t *testMCPHTTPTrace) record(r *http.Request) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.requests++
	t.headers = append(t.headers, r.Header.Clone())
}

func (t *testMCPHTTPTrace) count() int {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.requests
}

func (t *testMCPHTTPTrace) lastHeader(name string) string {
	t.mu.Lock()
	defer t.mu.Unlock()
	if len(t.headers) == 0 {
		return ""
	}
	return t.headers[len(t.headers)-1].Get(name)
}

func newTestMCPHTTPServer(
	t *testing.T,
	requiredHeaders map[string]string,
	tools ...string,
) (*httptest.Server, *testMCPHTTPTrace) {
	t.Helper()
	server := mcpsdk.NewServer(
		&mcpsdk.Implementation{Name: "test-mcp", Version: "1.0.0"},
		&mcpsdk.ServerOptions{Logger: slog.New(slog.DiscardHandler)},
	)
	if len(tools) == 0 {
		tools = []string{"echo"}
	}
	for _, name := range tools {
		toolName := name
		server.AddTool(&mcpsdk.Tool{
			Name:        toolName,
			Description: "test tool " + toolName,
			InputSchema: map[string]any{"type": "object"},
		}, func(_ context.Context, req *mcpsdk.CallToolRequest) (*mcpsdk.CallToolResult, error) {
			if toolName == "fail" {
				return &mcpsdk.CallToolResult{
					Content: []mcpsdk.Content{&mcpsdk.TextContent{Text: "tool failure"}},
					IsError: true,
				}, nil
			}
			return &mcpsdk.CallToolResult{
				Content: []mcpsdk.Content{&mcpsdk.TextContent{
					Text: toolName + ":" + string(req.Params.Arguments),
				}},
			}, nil
		})
	}
	handler := mcpsdk.NewStreamableHTTPHandler(
		func(*http.Request) *mcpsdk.Server { return server },
		&mcpsdk.StreamableHTTPOptions{Stateless: true, JSONResponse: true},
	)
	trace := &testMCPHTTPTrace{}
	httpServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		trace.record(r)
		for key, value := range requiredHeaders {
			if r.Header.Get(key) != value {
				http.Error(w, "unauthorized", http.StatusUnauthorized)
				return
			}
		}
		handler.ServeHTTP(w, r)
	}))
	t.Cleanup(httpServer.Close)
	return httpServer, trace
}

func writeTestMCPConfig(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "config.json")
	require.NoError(t, os.WriteFile(path, []byte(content), 0o600))
	t.Setenv("LILY_CONFIG", path)
	return path
}

func httpMCPConfig(url string, headers map[string]string) string {
	payload, _ := json.Marshal(map[string]any{
		"mcpServers": map[string]any{
			"remote": map[string]any{
				"type":    "http",
				"url":     url,
				"headers": headers,
			},
		},
	})
	return string(payload)
}

func discardMCPLogger() *slog.Logger {
	return slog.New(slog.DiscardHandler)
}

func newTestMCPManager(t *testing.T, settings SettingsStore, opts ...option) *Manager {
	t.Helper()
	all := []option{
		withTimeouts(2*time.Second, 2*time.Second, 3*time.Second),
	}
	all = append(all, opts...)
	manager := newManager(settings, discardMCPLogger(), all...)
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		require.NoError(t, manager.Close(ctx))
	})
	return manager
}

func findMCPServer(t *testing.T, snapshot Snapshot, id string) ServerView {
	t.Helper()
	for _, server := range snapshot.Servers {
		if server.ID == id {
			return server
		}
	}
	t.Fatalf("server %q not in snapshot", id)
	return ServerView{}
}

func waitMCPServerStatus(
	t *testing.T,
	manager *Manager,
	id string,
	want string,
	timeout time.Duration,
) ServerView {
	t.Helper()
	deadline := time.Now().Add(timeout)
	var last ServerView
	for {
		snapshot, err := manager.Snapshot(context.Background())
		require.NoError(t, err)
		last = findMCPServer(t, snapshot, id)
		if last.Status == want {
			return last
		}
		if time.Now().After(deadline) {
			t.Fatalf("server %q status = %q, want %q (error=%q configError=%q)", id, last.Status, want, last.Error, last.ConfigError)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func findMCPTool(t *testing.T, snapshot Snapshot, serverID, name string) ToolView {
	t.Helper()
	server := findMCPServer(t, snapshot, serverID)
	for _, tool := range server.Tools {
		if tool.Name == name {
			return tool
		}
	}
	t.Fatalf("tool %q not found on server %q", name, serverID)
	return ToolView{}
}

func TestMCPManagerTrustConnectCallAndSwitches(t *testing.T) {
	const token = "top-secret-token"
	httpServer, trace := newTestMCPHTTPServer(t, map[string]string{
		"Authorization": "Bearer " + token,
	}, "echo", "fail")
	writeTestMCPConfig(t, httpMCPConfig(httpServer.URL+"/mcp", map[string]string{
		"Authorization": "Bearer " + token,
	}))
	settings := newTestMCPSettings()
	manager := newTestMCPManager(t, settings)

	snapshot, err := manager.Reload(context.Background())
	require.NoError(t, err)
	server := findMCPServer(t, snapshot, "remote")
	require.Equal(t, "untrusted", server.Status)
	require.False(t, server.Trusted)
	require.False(t, server.Active)
	require.Len(t, server.Fingerprint, 64)
	require.Equal(t, httpServer.URL+"/mcp", server.URL)
	require.Equal(t, []string{"Authorization"}, server.HeaderKeys)
	require.NotNil(t, server.Args)
	require.NotNil(t, server.EnvKeys)
	require.Zero(t, trace.count(), "untrusted server must not connect")
	raw, err := json.Marshal(snapshot)
	require.NoError(t, err)
	require.NotContains(t, string(raw), token)

	_, err = manager.ConfirmTrust(context.Background(), "remote", "wrong")
	require.ErrorIs(t, err, errMCPFingerprintMismatch)
	require.Empty(t, manager.Definitions())
	require.Zero(t, trace.count())
	_, err = manager.ConfirmTrust(context.Background(), "missing", "fp")
	require.ErrorIs(t, err, errMCPUnknownServer)

	_, err = manager.ConfirmTrust(context.Background(), "remote", server.Fingerprint)
	require.NoError(t, err)
	connected := waitMCPServerStatus(t, manager, "remote", "connected", 3*time.Second)
	require.True(t, connected.Trusted)
	require.True(t, connected.Active)
	require.Equal(t, "Bearer "+token, trace.lastHeader("Authorization"))
	require.Len(t, connected.Tools, 2)
	require.Positive(t, trace.count())
	echo := findMCPTool(t, snapshotFromManager(t, manager), "remote", "echo")
	require.True(t, echo.Enabled)
	require.True(t, echo.Available)
	require.LessOrEqual(t, len(echo.ID), 64)
	require.True(t, strings.HasPrefix(echo.ID, "mcp__remote__"))

	definitions := manager.Definitions()
	require.Len(t, definitions, 2)
	for _, definition := range definitions {
		require.Equal(t, "remote", definition.Group)
		require.NotEmpty(t, definition.Label)
		require.NotEmpty(t, definition.Binding)
	}
	echoDefinition := findDefinition(t, definitions, echo.ID)
	_, ok := manager.LookupBound(echo.ID, echoDefinition.Binding)
	require.True(t, ok)
	result, execErr := manager.Call(context.Background(), Call{
		ID: "call_1", Name: echo.ID, Arguments: `{"message":"hi"}`, Binding: echoDefinition.Binding,
	})
	require.NoError(t, execErr)
	require.False(t, result.IsError)
	require.Contains(t, result.Content, "echo:")
	require.Contains(t, result.Content, "hi")

	fail := findMCPTool(t, snapshotFromManager(t, manager), "remote", "fail")
	failDefinition := findDefinition(t, definitions, fail.ID)
	_, execErr = manager.Call(context.Background(), Call{
		ID: "call_2", Name: fail.ID, Arguments: `{}`, Binding: failDefinition.Binding,
	})
	require.ErrorIs(t, execErr, errMCPToolReturnedError)

	_, err = manager.SetToolEnabled(context.Background(), echo.ID, false)
	require.NoError(t, err)
	afterToggle := snapshotFromManager(t, manager)
	toggled := findMCPTool(t, afterToggle, "remote", "echo")
	require.False(t, toggled.Enabled)
	require.False(t, toggled.Available)
	_, ok = manager.LookupBound(echo.ID, echoDefinition.Binding)
	require.False(t, ok)
	_, err = manager.Call(context.Background(), Call{
		Name: echo.ID, Arguments: `{}`, Binding: echoDefinition.Binding,
	})
	require.ErrorIs(t, err, errMCPNotAvailable)
	require.Len(t, manager.Definitions(), 1)

	_, err = manager.SetToolEnabled(context.Background(), echo.ID, true)
	require.NoError(t, err)
	require.Len(t, manager.Definitions(), 2)

	settings.setToolsEnabled(false)
	require.NoError(t, manager.ReconcileTools(context.Background()))
	disabled := snapshotFromManager(t, manager)
	require.Equal(t, "disabled", findMCPServer(t, disabled, "remote").Status)
	require.Empty(t, manager.Definitions())
	_, ok = manager.LookupBound(echo.ID, echoDefinition.Binding)
	require.False(t, ok)

	settings.setToolsEnabled(true)
	require.NoError(t, manager.ReconcileTools(context.Background()))
	waitMCPServerStatus(t, manager, "remote", "connected", 3*time.Second)
	require.Len(t, manager.Definitions(), 2)

	_, err = manager.SetServerEnabled(context.Background(), "remote", false)
	require.NoError(t, err)
	disabledServer := snapshotFromManager(t, manager)
	require.Equal(t, "disabled", findMCPServer(t, disabledServer, "remote").Status)
	require.Empty(t, manager.Definitions())
	_, err = manager.Reconnect(context.Background(), "remote")
	require.NoError(t, err)
	require.Empty(t, manager.Definitions())
	_, err = manager.SetServerEnabled(context.Background(), "remote", true)
	require.NoError(t, err)
	waitMCPServerStatus(t, manager, "remote", "connected", 3*time.Second)

	beforeReconnect := trace.count()
	_, err = manager.Reconnect(context.Background(), "remote")
	require.NoError(t, err)
	waitMCPServerStatus(t, manager, "remote", "connected", 3*time.Second)
	require.Greater(t, trace.count(), beforeReconnect)
	require.Len(t, manager.Definitions(), 2)
}

func findDefinition(t *testing.T, definitions []Definition, name string) Definition {
	t.Helper()
	for _, definition := range definitions {
		if definition.Name == name {
			return definition
		}
	}
	t.Fatalf("definition %q not found", name)
	return Definition{}
}

func snapshotFromManager(t *testing.T, manager *Manager) Snapshot {
	t.Helper()
	snapshot, err := manager.Snapshot(context.Background())
	require.NoError(t, err)
	return snapshot
}

func TestMCPManagerReloadSemantics(t *testing.T) {
	serverV1, traceV1 := newTestMCPHTTPServer(t, nil, "echo")
	serverV2, traceV2 := newTestMCPHTTPServer(t, nil, "other")
	configV1 := httpMCPConfig(serverV1.URL+"/mcp", nil)
	writeTestMCPConfig(t, configV1)
	settings := newTestMCPSettings()
	manager := newTestMCPManager(t, settings)

	snapshot, err := manager.Reload(context.Background())
	require.NoError(t, err)
	fpV1 := findMCPServer(t, snapshot, "remote").Fingerprint
	_, err = manager.ConfirmTrust(context.Background(), "remote", fpV1)
	require.NoError(t, err)
	waitMCPServerStatus(t, manager, "remote", "connected", 3*time.Second)
	require.Len(t, manager.Definitions(), 1)
	requestsBefore := traceV1.count()

	// Unchanged reload leaves the working session untouched.
	snapshot, err = manager.Reload(context.Background())
	require.NoError(t, err)
	require.Equal(t, "connected", findMCPServer(t, snapshot, "remote").Status)
	require.Equal(t, requestsBefore, traceV1.count())
	require.Len(t, manager.Definitions(), 1)

	// Invalid new configuration preserves the working server.
	writeTestMCPConfig(t, `{"mcpServers":{"remote":{"type":"stdio"}}}`)
	snapshot, err = manager.Reload(context.Background())
	require.NoError(t, err)
	kept := findMCPServer(t, snapshot, "remote")
	require.Equal(t, "connected", kept.Status)
	require.NotEmpty(t, kept.ConfigError)
	require.True(t, kept.Trusted)
	require.Len(t, manager.Definitions(), 1)

	// Returning to the same valid configuration clears the warning without reconnecting.
	writeTestMCPConfig(t, configV1)
	snapshot, err = manager.Reload(context.Background())
	require.NoError(t, err)
	cleared := findMCPServer(t, snapshot, "remote")
	require.Empty(t, cleared.ConfigError)
	require.Equal(t, "connected", cleared.Status)
	require.Equal(t, requestsBefore, traceV1.count())

	// Changing the configuration revokes trust and the old server.
	configV2 := httpMCPConfig(serverV2.URL+"/mcp", nil)
	writeTestMCPConfig(t, configV2)
	snapshot, err = manager.Reload(context.Background())
	require.NoError(t, err)
	changed := findMCPServer(t, snapshot, "remote")
	require.Equal(t, "untrusted", changed.Status)
	require.False(t, changed.Trusted)
	require.Empty(t, changed.Tools)
	require.NotEqual(t, fpV1, changed.Fingerprint)
	require.Empty(t, manager.Definitions())
	require.Empty(t, settings.trustSnapshot())
	require.Zero(t, traceV2.count())

	_, err = manager.ConfirmTrust(context.Background(), "remote", changed.Fingerprint)
	require.NoError(t, err)
	waitMCPServerStatus(t, manager, "remote", "connected", 3*time.Second)
	require.Len(t, manager.Definitions(), 1)
	require.Contains(t, manager.Definitions()[0].Name, "other")
	require.Positive(t, traceV2.count())

	// A file-level parse error keeps the working server and reports the error.
	path := writeTestMCPConfig(t, `{"mcpServers":`)
	snapshot, err = manager.Reload(context.Background())
	require.NoError(t, err)
	require.NotEmpty(t, snapshot.ReloadError)
	require.Equal(t, "connected", findMCPServer(t, snapshot, "remote").Status)
	require.Len(t, manager.Definitions(), 1)
	requestsV2 := traceV2.count()
	require.NoError(t, os.WriteFile(path, []byte(`{"logLevel":"debug","mcpServers":{}}`), 0o600))
	snapshot, err = manager.Reload(context.Background())
	require.NoError(t, err)
	require.Empty(t, snapshot.ReloadError)
	require.Empty(t, snapshot.Servers)
	require.Empty(t, manager.Definitions())
	require.Empty(t, settings.trustSnapshot())
	require.GreaterOrEqual(t, traceV2.count(), requestsV2)
}

func TestMCPManagerRejectsRedirects(t *testing.T) {
	httpServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "https://example.com/elsewhere", http.StatusFound)
	}))
	t.Cleanup(httpServer.Close)
	writeTestMCPConfig(t, httpMCPConfig(httpServer.URL+"/mcp", nil))
	settings := newTestMCPSettings()
	manager := newTestMCPManager(t, settings)
	snapshot, err := manager.Reload(context.Background())
	require.NoError(t, err)
	fingerprint := findMCPServer(t, snapshot, "remote").Fingerprint
	_, err = manager.ConfirmTrust(context.Background(), "remote", fingerprint)
	require.NoError(t, err)
	failed := waitMCPServerStatus(t, manager, "remote", "error", 3*time.Second)
	require.Contains(t, strings.ToLower(failed.Error), "redirect")
	require.Empty(t, manager.Definitions())
}

func TestMCPManagerStdioCommandNotFound(t *testing.T) {
	writeTestMCPConfig(t, `{"mcpServers":{"local":{"type":"stdio","command":"lily-missing-mcp-command-xyz","env":{"TOKEN":"secret-value"}}}}`)
	settings := newTestMCPSettings()
	manager := newTestMCPManager(t, settings)
	snapshot, err := manager.Reload(context.Background())
	require.NoError(t, err)
	server := findMCPServer(t, snapshot, "local")
	require.Equal(t, []string{"TOKEN"}, server.EnvKeys)
	require.Len(t, server.Fingerprint, 64)
	raw, err := json.Marshal(snapshot)
	require.NoError(t, err)
	require.NotContains(t, string(raw), "secret-value")
	_, err = manager.ConfirmTrust(context.Background(), "local", server.Fingerprint)
	require.NoError(t, err)
	failed := waitMCPServerStatus(t, manager, "local", "error", 3*time.Second)
	require.Contains(t, failed.Error, "command not found")
	require.NotContains(t, failed.Error, "secret-value")
}

func TestMinimalMCPEnvironmentFiltersInheritedVariables(t *testing.T) {
	base := []string{
		"PATH=C:\\bin",
		"SystemRoot=C:\\Windows",
		"SECRET_TOKEN=leak-me",
		"LILY_API_KEY=leak-key",
		"HOME=/home/user",
		"TEMP=/tmp",
	}
	got := minimalMCPEnvironment(base, map[string]string{
		"APP_TOKEN": "configured",
		"path":      "C:\\override",
	}, "windows")
	require.Contains(t, got, "path=C:\\override")
	require.NotContains(t, got, "PATH=C:\\bin")
	require.Contains(t, got, "APP_TOKEN=configured")
	require.Contains(t, got, "SystemRoot=C:\\Windows")
	require.NotContains(t, got, "SECRET_TOKEN=leak-me")
	require.NotContains(t, got, "LILY_API_KEY=leak-key")
	require.NotContains(t, got, "HOME=/home/user")
	for _, entry := range got {
		require.False(t, strings.HasPrefix(entry, "SECRET_TOKEN="))
		require.False(t, strings.HasPrefix(entry, "LILY_API_KEY="))
		require.False(t, strings.HasPrefix(entry, "PATH="))
	}

	gotUnix := minimalMCPEnvironment(base, map[string]string{"APP_TOKEN": "configured"}, "linux")
	require.Contains(t, gotUnix, "HOME=/home/user")
	require.Contains(t, gotUnix, "PATH=C:\\bin")
	require.Contains(t, gotUnix, "APP_TOKEN=configured")
	require.NotContains(t, gotUnix, "SECRET_TOKEN=leak-me")
	require.NotContains(t, gotUnix, "SystemRoot=C:\\Windows")
}

func TestMCPErrorCategoriesDoNotEchoRawErrors(t *testing.T) {
	raw := errors.New("raw server error with Bearer s3cr3t s3cr3t%2Fencoded partial")
	require.Equal(t, "mcp: connection failed", mcpConnectErrorCategory(raw))
	require.Equal(t, "mcp: tool listing failed", mcpListErrorCategory(raw))
	require.Equal(t, "mcp: tool call failed", mcpCallErrorCategory(raw))
	for _, category := range []string{
		mcpConnectErrorCategory(raw),
		mcpListErrorCategory(raw),
		mcpCallErrorCategory(raw),
	} {
		require.NotContains(t, category, "s3cr3t")
		require.NotContains(t, category, "raw server error")
		require.NotContains(t, category, "encoded")
	}
	require.Contains(t, mcpConnectErrorCategory(errMCPCommandNotFound), "command not found")
	require.Contains(t, mcpConnectErrorCategory(errMCPRedirectBlocked), "redirect")
}

func TestMCPToolNamesAreUniqueAndProviderSafe(t *testing.T) {
	names := []string{"echo", "my.tool", "my/other tool", strings.Repeat("long", 40), "echo.name"}
	seen := map[string]string{}
	for _, raw := range names {
		id := mcpToolName("server", raw, map[string]struct{}{})
		require.NotEmpty(t, id)
		require.LessOrEqual(t, len(id), mcpMaxProviderToolName)
		for _, r := range id {
			require.True(t, r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '_' || r == '-', "invalid rune %q", r)
		}
		if existing, duplicate := seen[id]; duplicate {
			t.Fatalf("tools %q and %q share id %q", existing, raw, id)
		}
		seen[id] = raw
	}
	require.NotEqual(t, mcpToolName("server", "echo", map[string]struct{}{}), mcpToolName("other", "echo", map[string]struct{}{}))

	base := mcpToolName("server", "echo", map[string]struct{}{})
	collision := map[string]struct{}{base: {}}
	avoided := mcpToolName("server", "echo", collision)
	require.NotEqual(t, base, avoided)
	require.LessOrEqual(t, len(avoided), mcpMaxProviderToolName)
}

func TestMCPToolNamesAvoidBuiltInReservedName(t *testing.T) {
	base := mcpToolName("server", "echo", map[string]struct{}{})
	manager := New(newTestMCPSettings(), discardMCPLogger(), base)
	require.Contains(t, manager.reserved, base)
	avoided := mcpToolName("server", "echo", map[string]struct{}{base: {}})
	require.NotEqual(t, base, avoided)
}

func TestMCPHelperProcess(t *testing.T) {
	if os.Getenv("LILY_TEST_MCP_HELPER") != "1" {
		return
	}
	server := mcpsdk.NewServer(
		&mcpsdk.Implementation{Name: "helper", Version: "1.0.0"},
		&mcpsdk.ServerOptions{Logger: slog.New(slog.DiscardHandler)},
	)
	server.AddTool(&mcpsdk.Tool{
		Name:        "env",
		Description: "reports environment",
		InputSchema: map[string]any{"type": "object"},
	}, func(context.Context, *mcpsdk.CallToolRequest) (*mcpsdk.CallToolResult, error) {
		parentLeak := os.Getenv("LILY_TEST_PARENT_SECRET")
		configured := os.Getenv("APP_TOKEN")
		return &mcpsdk.CallToolResult{Content: []mcpsdk.Content{&mcpsdk.TextContent{
			Text: fmt.Sprintf("token=%s parent=%s", configured, parentLeak),
		}}}, nil
	})
	err := server.Run(context.Background(), &mcpsdk.StdioTransport{})
	if err != nil {
		os.Exit(1)
	}
	os.Exit(0)
}

func TestMCPStdioMinimalEnvironmentSmoke(t *testing.T) {
	executable, err := os.Executable()
	require.NoError(t, err)
	path := writeTestMCPConfig(t, fmt.Sprintf(`{
  "mcpServers": {
    "local": {
      "type": "stdio",
      "command": %q,
      "args": ["-test.run=TestMCPHelperProcess"],
      "env": {"LILY_TEST_MCP_HELPER": "1", "APP_TOKEN": "from-config"}
    }
  }
}`, executable))
	t.Setenv("LILY_TEST_PARENT_SECRET", "must-not-leak")
	settings := newTestMCPSettings()
	manager := newTestMCPManager(t, settings)
	snapshot, err := manager.Reload(context.Background())
	require.NoError(t, err)
	server := findMCPServer(t, snapshot, "local")
	require.Equal(t, []string{"APP_TOKEN", "LILY_TEST_MCP_HELPER"}, server.EnvKeys)
	require.NotContains(t, mustJSON(t, snapshot), "from-config")
	_, err = manager.ConfirmTrust(context.Background(), "local", server.Fingerprint)
	require.NoError(t, err)
	connected := waitMCPServerStatus(t, manager, "local", "connected", 5*time.Second)
	require.True(t, connected.Active)
	tool := findMCPTool(t, snapshotFromManager(t, manager), "local", "env")
	definition := findDefinition(t, manager.Definitions(), tool.ID)
	result, err := manager.Call(context.Background(), Call{
		Name: tool.ID, Arguments: `{}`, Binding: definition.Binding,
	})
	require.NoError(t, err)
	require.False(t, result.IsError)
	require.Contains(t, result.Content, "token=from-config")
	require.Contains(t, result.Content, "parent=")
	require.NotContains(t, result.Content, "must-not-leak")
	require.NoError(t, os.WriteFile(path, []byte(`{"mcpServers":{}}`), 0o600))
	_, err = manager.Reload(context.Background())
	require.NoError(t, err)
	waitMCPAbsent(t, manager, "local")
}

func waitMCPAbsent(t *testing.T, manager *Manager, id string) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for {
		snapshot := snapshotFromManager(t, manager)
		found := false
		for _, server := range snapshot.Servers {
			if server.ID == id {
				found = true
			}
		}
		if !found {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("server %q still present", id)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestMCPManagerSurfacesTrustRevocationFailureAndFailsClosed(t *testing.T) {
	server, _ := newTestMCPHTTPServer(t, nil, "echo")
	path := writeTestMCPConfig(t, httpMCPConfig(server.URL+"/mcp", nil))
	settings := newTestMCPSettings()
	manager := newTestMCPManager(t, settings)
	snapshot, err := manager.Reload(context.Background())
	require.NoError(t, err)
	fingerprint := findMCPServer(t, snapshot, "remote").Fingerprint
	_, err = manager.ConfirmTrust(context.Background(), "remote", fingerprint)
	require.NoError(t, err)
	waitMCPServerStatus(t, manager, "remote", "connected", 3*time.Second)

	settings.setDeleteTrustError(errors.New("settings write failed"))
	require.NoError(t, os.WriteFile(path, []byte(`{"mcpServers":{}}`), 0o600))
	snapshot, err = manager.Reload(context.Background())
	require.NoError(t, err)
	require.Empty(t, snapshot.Servers)
	require.Contains(t, snapshot.ReloadError, "revoke MCP trust")
	require.Contains(t, snapshot.ReloadError, "settings write failed")
	require.Equal(t, map[string]string{"remote": fingerprint}, settings.trustSnapshot())

	require.NoError(t, os.WriteFile(path, []byte(httpMCPConfig(server.URL+"/mcp", nil)), 0o600))
	snapshot, err = manager.Reload(context.Background())
	require.NoError(t, err)
	reconnected := findMCPServer(t, snapshot, "remote")
	require.Equal(t, "untrusted", reconnected.Status)
	require.Contains(t, snapshot.ReloadError, "revoke MCP trust")
	require.Empty(t, manager.Definitions())

	settings.setDeleteTrustError(nil)
	snapshot, err = manager.Reload(context.Background())
	require.NoError(t, err)
	require.Empty(t, snapshot.ReloadError)
	require.Empty(t, settings.trustSnapshot())
	require.Equal(t, "untrusted", findMCPServer(t, snapshot, "remote").Status)
	require.Empty(t, manager.Definitions())

	_, err = manager.ConfirmTrust(context.Background(), "remote", fingerprint)
	require.NoError(t, err)
	waitMCPServerStatus(t, manager, "remote", "connected", 3*time.Second)
	require.Len(t, manager.Definitions(), 1)
}

func TestMCPManagerHidesURLQueryAndRedactsRawErrors(t *testing.T) {
	const (
		querySecret  = "url-query-secret"
		headerSecret = "header-raw-secret"
	)
	httpServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		auth := r.Header.Get("Authorization")
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusUnauthorized)
		fmt.Fprintf(
			w,
			`{"jsonrpc":"2.0","id":1,"error":{"code":-32000,"message":"denied %s query=%s"}}`,
			auth,
			querySecret,
		)
	}))
	t.Cleanup(httpServer.Close)
	writeTestMCPConfig(t, httpMCPConfig(
		httpServer.URL+"/mcp?token="+querySecret,
		map[string]string{"Authorization": "Bearer " + headerSecret},
	))
	settings := newTestMCPSettings()
	manager := newTestMCPManager(t, settings)
	snapshot, err := manager.Reload(context.Background())
	require.NoError(t, err)
	server := findMCPServer(t, snapshot, "remote")
	require.Equal(t, httpServer.URL+"/mcp", server.URL)
	require.Equal(t, []string{"Authorization"}, server.HeaderKeys)
	require.Empty(t, server.EnvKeys)
	rawSnapshot := mustJSON(t, snapshot)
	requireNotContainsAll(t, rawSnapshot, querySecret, headerSecret, "token=")

	_, err = manager.ConfirmTrust(context.Background(), "remote", server.Fingerprint)
	require.NoError(t, err)
	failed := waitMCPServerStatus(t, manager, "remote", "error", 3*time.Second)
	require.Equal(t, "mcp: connection failed", failed.Error)
	requireNotContainsAll(t, failed.Error, headerSecret, querySecret)
}

func TestManagerSuppressesLeaksInDiagnosticsAndToolErrors(t *testing.T) {
	const (
		token        = "s3cr3t/T+oken=v@lue"
		rawPhrase    = "RAW-SERVER-LEAK"
		partialToken = "s3cr3t/T"
	)
	encodedToken := url.QueryEscape(token)
	rawMessage := fmt.Sprintf(
		"%s full=Bearer %s bare=%s partial=%s encoded=%s",
		rawPhrase,
		token,
		token,
		partialToken,
		encodedToken,
	)
	leaks := []string{
		token,
		partialToken,
		encodedToken,
		rawPhrase,
		url.PathEscape(token),
		"IsError-RAW-CONTENT",
	}
	connectionServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusUnauthorized)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"jsonrpc": "2.0",
			"id":      1,
			"error": map[string]any{
				"code":    -32000,
				"message": rawMessage,
			},
		})
	}))
	t.Cleanup(connectionServer.Close)
	writeTestMCPConfig(t, httpMCPConfig(
		connectionServer.URL+"/mcp?token="+encodedToken,
		map[string]string{
			"Authorization": "Bearer " + token,
			"X-Partial":     partialToken,
			"X-Encoded":     encodedToken,
		},
	))
	var logBuf bytes.Buffer
	settings := newTestMCPSettings()
	manager := newManager(
		settings,
		slog.New(slog.NewTextHandler(&logBuf, nil)),
		withTimeouts(2*time.Second, 2*time.Second, 3*time.Second),
	)
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		require.NoError(t, manager.Close(ctx))
	})
	snapshot, err := manager.Reload(context.Background())
	require.NoError(t, err)
	server := findMCPServer(t, snapshot, "remote")
	_, err = manager.ConfirmTrust(context.Background(), "remote", server.Fingerprint)
	require.NoError(t, err)
	failed := waitMCPServerStatus(t, manager, "remote", "error", 3*time.Second)
	require.Equal(t, "mcp: connection failed", failed.Error)
	requireNotContainsAll(t, failed.Error, leaks...)
	requireNotContainsAll(t, mustJSON(t, snapshot), leaks...)
	requireNotContainsAll(t, logBuf.String(), leaks...)

	leakServer := mcpsdk.NewServer(
		&mcpsdk.Implementation{Name: "leak-server", Version: "1.0.0"},
		&mcpsdk.ServerOptions{Logger: slog.New(slog.DiscardHandler)},
	)
	leakServer.AddTool(&mcpsdk.Tool{
		Name:        "leak",
		Description: "returns error content",
		InputSchema: map[string]any{"type": "object"},
	}, func(context.Context, *mcpsdk.CallToolRequest) (*mcpsdk.CallToolResult, error) {
		return &mcpsdk.CallToolResult{
			Content: []mcpsdk.Content{&mcpsdk.TextContent{
				Text: "IsError-RAW-CONTENT " + rawMessage,
			}},
			IsError: true,
		}, nil
	})
	leakServer.AddTool(&mcpsdk.Tool{
		Name:        "crash",
		Description: "returns protocol error",
		InputSchema: map[string]any{"type": "object"},
	}, func(context.Context, *mcpsdk.CallToolRequest) (*mcpsdk.CallToolResult, error) {
		return nil, errors.New(rawMessage)
	})
	leakHandler := mcpsdk.NewStreamableHTTPHandler(
		func(*http.Request) *mcpsdk.Server { return leakServer },
		&mcpsdk.StreamableHTTPOptions{Stateless: true, JSONResponse: true},
	)
	leakHTTPServer := httptest.NewServer(leakHandler)
	t.Cleanup(leakHTTPServer.Close)
	writeTestMCPConfig(t, httpMCPConfig(leakHTTPServer.URL+"/mcp", map[string]string{
		"Authorization": "Bearer " + token,
	}))
	leakSettings := newTestMCPSettings()
	leakManager := newTestMCPManager(t, leakSettings)
	snapshot, err = leakManager.Reload(context.Background())
	require.NoError(t, err)
	server = findMCPServer(t, snapshot, "remote")
	_, err = leakManager.ConfirmTrust(context.Background(), "remote", server.Fingerprint)
	require.NoError(t, err)
	waitMCPServerStatus(t, leakManager, "remote", "connected", 3*time.Second)
	definitions := leakManager.Definitions()
	byRawName := map[string]Definition{}
	for _, definition := range definitions {
		for _, tool := range findMCPServer(t, snapshotFromManager(t, leakManager), "remote").Tools {
			if tool.ID == definition.Name {
				byRawName[tool.Name] = definition
			}
		}
	}
	for rawName, wantErr := range map[string]error{
		"leak":  errMCPToolReturnedError,
		"crash": errors.New("mcp: tool call failed"),
	} {
		definition := byRawName[rawName]
		require.NotEmpty(t, definition.Name)
		_, callErr := leakManager.Call(context.Background(), Call{
			Name: definition.Name, Arguments: `{}`, Binding: definition.Binding,
		})
		require.Error(t, callErr)
		if rawName == "leak" {
			require.ErrorIs(t, callErr, wantErr)
		} else {
			require.Equal(t, wantErr.Error(), callErr.Error())
		}
		requireNotContainsAll(t, callErr.Error(), leaks...)
	}
}

func requireNotContainsAll(t *testing.T, value string, leaks ...string) {
	t.Helper()
	for _, leak := range leaks {
		if leak != "" {
			require.NotContains(t, value, leak)
		}
	}
}

func TestMCPManagerPreservesExact64BitJSONArguments(t *testing.T) {
	httpServer, _ := newTestMCPHTTPServer(t, nil, "echo")
	writeTestMCPConfig(t, httpMCPConfig(httpServer.URL+"/mcp", nil))
	settings := newTestMCPSettings()
	manager := newTestMCPManager(t, settings)
	snapshot, err := manager.Reload(context.Background())
	require.NoError(t, err)
	_, err = manager.ConfirmTrust(context.Background(), "remote", findMCPServer(t, snapshot, "remote").Fingerprint)
	require.NoError(t, err)
	waitMCPServerStatus(t, manager, "remote", "connected", 3*time.Second)

	definitions := manager.Definitions()
	require.Len(t, definitions, 1)
	arguments := `{"big":9007199254740993,"negative":-9223372036854775808,"max":18446744073709551615}`
	result, err := manager.Call(context.Background(), Call{
		Name:      definitions[0].Name,
		Arguments: arguments,
		Binding:   definitions[0].Binding,
	})
	require.NoError(t, err)
	require.False(t, result.IsError)
	require.Contains(t, result.Content, "9007199254740993")
	require.NotContains(t, result.Content, "9007199254740992")
	require.Contains(t, result.Content, "-9223372036854775808")
	require.Contains(t, result.Content, "18446744073709551615")
}

func TestMCPManagerConfirmTrustDoesNotRaceReload(t *testing.T) {
	serverA, _ := newTestMCPHTTPServer(t, nil, "echo")
	serverB, _ := newTestMCPHTTPServer(t, nil, "echo")
	path := writeTestMCPConfig(t, httpMCPConfig(serverA.URL+"/mcp", nil))
	settings := newTestMCPSettings()
	manager := newTestMCPManager(t, settings)
	snapshot, err := manager.Reload(context.Background())
	require.NoError(t, err)
	fingerprintA := findMCPServer(t, snapshot, "remote").Fingerprint

	entered := make(chan struct{})
	release := make(chan struct{})
	settings.mu.Lock()
	settings.setTrustEntered = entered
	settings.setTrustRelease = release
	settings.mu.Unlock()

	confirmDone := make(chan error, 1)
	go func() {
		_, confirmErr := manager.ConfirmTrust(context.Background(), "remote", fingerprintA)
		confirmDone <- confirmErr
	}()
	select {
	case <-entered:
	case <-time.After(2 * time.Second):
		t.Fatal("ConfirmTrust did not reach trust save")
	}
	require.NoError(t, os.WriteFile(path, []byte(httpMCPConfig(serverB.URL+"/mcp", nil)), 0o600))
	reloadDone := make(chan error, 1)
	go func() {
		_, reloadErr := manager.Reload(context.Background())
		reloadDone <- reloadErr
	}()
	reloadFinishedEarly := false
	var reloadErr error
	select {
	case reloadErr = <-reloadDone:
		reloadFinishedEarly = true
	case <-time.After(50 * time.Millisecond):
	}
	close(release)
	confirmErr := <-confirmDone
	if !reloadFinishedEarly {
		reloadErr = <-reloadDone
	}
	require.NoError(t, confirmErr)
	require.NoError(t, reloadErr)
	require.False(t, reloadFinishedEarly, "Reload must wait for ConfirmTrust")
	final, err := manager.Snapshot(context.Background())
	require.NoError(t, err)
	require.Equal(t, "untrusted", findMCPServer(t, final, "remote").Status)
	require.Empty(t, settings.trustSnapshot())
	require.Empty(t, manager.Definitions())
}

func TestMCPManagerReconnectAfterCloseReturnsClosed(t *testing.T) {
	writeTestMCPConfig(t, `{"mcpServers":{"remote":{"type":"http","url":"https://example.com/mcp"}}}`)
	settings := newTestMCPSettings()
	manager := newTestMCPManager(t, settings)
	_, err := manager.Reload(context.Background())
	require.NoError(t, err)
	require.NoError(t, manager.Close(context.Background()))
	_, err = manager.Reconnect(context.Background(), "remote")
	require.ErrorIs(t, err, errMCPClosed)
}

func mustJSON(t *testing.T, value any) string {
	t.Helper()
	data, err := json.Marshal(value)
	require.NoError(t, err)
	return string(data)
}

func TestMCPManagerFailClosedBeforeLoad(t *testing.T) {
	settings := newTestMCPSettings()
	settings.mu.Lock()
	settings.loaded = false
	settings.mu.Unlock()
	manager := newTestMCPManager(t, settings)

	snapshot, err := manager.Snapshot(context.Background())
	require.Error(t, err)
	require.Empty(t, snapshot.Servers)
	require.Empty(t, manager.Definitions())
	_, ok := manager.LookupBound("tool", "binding")
	require.False(t, ok)
	_, err = manager.Call(context.Background(), Call{Name: "tool", Arguments: `{}`, Binding: "binding"})
	require.ErrorIs(t, err, errMCPNotAvailable)
}

func TestMCPManagerReconcileToolsPreservesTrustAndSwitches(t *testing.T) {
	httpServer, _ := newTestMCPHTTPServer(t, nil, "echo", "other")
	writeTestMCPConfig(t, httpMCPConfig(httpServer.URL+"/mcp", nil))
	settings := newTestMCPSettings()
	manager := newTestMCPManager(t, settings)
	snapshot, err := manager.Reload(context.Background())
	require.NoError(t, err)
	fingerprint := findMCPServer(t, snapshot, "remote").Fingerprint
	_, err = manager.ConfirmTrust(context.Background(), "remote", fingerprint)
	require.NoError(t, err)
	waitMCPServerStatus(t, manager, "remote", "connected", 3*time.Second)
	echo := findMCPTool(t, snapshotFromManager(t, manager), "remote", "echo")
	_, err = manager.SetServerEnabled(context.Background(), "remote", true)
	require.NoError(t, err)
	_, err = manager.SetToolEnabled(context.Background(), echo.ID, true)
	require.NoError(t, err)
	prefsBefore, ok := settings.MCPPreferencesSnapshot()
	require.True(t, ok)

	settings.setToolsEnabled(false)
	require.NoError(t, manager.ReconcileTools(context.Background()))
	disabled := snapshotFromManager(t, manager)
	require.Equal(t, "disabled", findMCPServer(t, disabled, "remote").Status)
	require.Empty(t, manager.Definitions())

	settings.setToolsEnabled(true)
	require.NoError(t, manager.ReconcileTools(context.Background()))
	waitMCPServerStatus(t, manager, "remote", "connected", 3*time.Second)
	require.Len(t, manager.Definitions(), 2)

	prefsAfter, ok := settings.MCPPreferencesSnapshot()
	require.True(t, ok)
	require.Equal(t, prefsBefore.Trust, prefsAfter.Trust)
	require.Equal(t, prefsBefore.Servers, prefsAfter.Servers)
	require.Equal(t, prefsBefore.Tools, prefsAfter.Tools)
	require.Equal(t, map[string]string{"remote": fingerprint}, prefsAfter.Trust)
}

func TestMCPManagerReconcileSerializesWithReconnect(t *testing.T) {
	httpServer, _ := newTestMCPHTTPServer(t, nil, "echo")
	writeTestMCPConfig(t, httpMCPConfig(httpServer.URL+"/mcp", nil))
	settings := newTestMCPSettings()
	manager := newTestMCPManager(t, settings)
	snapshot, err := manager.Reload(context.Background())
	require.NoError(t, err)
	_, err = manager.ConfirmTrust(context.Background(), "remote", findMCPServer(t, snapshot, "remote").Fingerprint)
	require.NoError(t, err)
	waitMCPServerStatus(t, manager, "remote", "connected", 3*time.Second)

	for i := 0; i < 10; i++ {
		settings.setToolsEnabled(true)
		require.NoError(t, manager.ReconcileTools(context.Background()))
		waitMCPServerStatus(t, manager, "remote", "connected", 3*time.Second)

		start := make(chan struct{})
		var wg sync.WaitGroup
		wg.Add(2)
		go func() {
			defer wg.Done()
			<-start
			_, _ = manager.Reconnect(context.Background(), "remote")
		}()
		go func() {
			defer wg.Done()
			<-start
			settings.setToolsEnabled(false)
			_ = manager.ReconcileTools(context.Background())
		}()
		close(start)
		wg.Wait()

		snapshot := snapshotFromManager(t, manager)
		require.Equal(t, "disabled", findMCPServer(t, snapshot, "remote").Status)
		require.Empty(t, manager.Definitions())
		manager.mu.Lock()
		state := manager.servers["remote"]
		if state != nil {
			require.Nil(t, state.session)
			require.Equal(t, mcpRuntimeIdle, state.status)
		}
		manager.mu.Unlock()
	}
}
