package bootstrap

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/require"

	mcptools "github.com/lynvael/Lily/internal/bootstrap/internal/mcptools"
	mcpui "github.com/lynvael/Lily/internal/bootstrap/internal/mcpui"
	toolsexecutor "github.com/lynvael/Lily/internal/bootstrap/internal/toolsexecutor"
	conversationapp "github.com/lynvael/Lily/internal/conversation/app"
	convdomain "github.com/lynvael/Lily/internal/conversation/domain"
	convports "github.com/lynvael/Lily/internal/conversation/ports"
	"github.com/lynvael/Lily/internal/engines"
	"github.com/lynvael/Lily/internal/mcp"
	settingsdomain "github.com/lynvael/Lily/internal/settings/domain"
	"github.com/lynvael/Lily/internal/toolpool"
	"github.com/lynvael/Lily/internal/toolprefs"
	"github.com/lynvael/Lily/internal/tools"
)

type boundToolRegistry interface {
	tools.Registry[conversationapp.ReplyEvent]
	LookupBound(name, binding string) (tools.Tool[conversationapp.ReplyEvent], bool)
}

func newBoundToolRegistry(
	t *testing.T,
	base tools.Registry[conversationapp.ReplyEvent],
	manager *mcp.Manager,
	settings *testMCPSettings,
) boundToolRegistry {
	t.Helper()
	return toolpool.New(
		base,
		settings.accessProvider(),
		mcptools.NewSource[conversationapp.ReplyEvent](manager),
	)
}

type testMCPSettings struct {
	mu     sync.Mutex
	access settingsdomain.ToolsAccess
	prefs  settingsdomain.MCPPreferences
}

func newTestMCPSettings() *testMCPSettings {
	return &testMCPSettings{
		access: settingsdomain.ToolsAccess{Enabled: true},
		prefs: settingsdomain.MCPPreferences{
			Servers: map[string]bool{},
			Tools:   map[string]bool{},
			Trust:   map[string]string{},
		},
	}
}

func cloneTestMCPPrefs(prefs settingsdomain.MCPPreferences) settingsdomain.MCPPreferences {
	out := settingsdomain.MCPPreferences{
		Servers: map[string]bool{},
		Tools:   map[string]bool{},
		Trust:   map[string]string{},
	}
	for key, value := range prefs.Servers {
		out.Servers[key] = value
	}
	for key, value := range prefs.Tools {
		out.Tools[key] = value
	}
	for key, value := range prefs.Trust {
		out.Trust[key] = value
	}
	return out
}

func (s *testMCPSettings) ToolsAccessSnapshot() (settingsdomain.ToolsAccess, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.access, true
}

func (s *testMCPSettings) accessProvider() toolpool.AccessProvider {
	return func() (toolpool.Access, bool) {
		access, ok := s.ToolsAccessSnapshot()
		if !ok {
			return toolpool.Access{}, false
		}
		return toolpool.Access{
			Enabled:    access.Enabled,
			Generation: access.Generation,
		}, true
	}
}

func (s *testMCPSettings) UpdateToolsEnabled(_ context.Context, enabled bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.access.Enabled != enabled {
		s.access.Generation++
	}
	s.access.Enabled = enabled
	return nil
}

func (s *testMCPSettings) MCPPreferencesSnapshot() (settingsdomain.MCPPreferences, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return cloneTestMCPPrefs(s.prefs), true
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
	defer s.mu.Unlock()
	s.prefs.Trust[id] = fingerprint
	return nil
}

func (s *testMCPSettings) DeleteMCPTrust(_ context.Context, id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.prefs.Trust, id)
	return nil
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

func newTestMCPManager(
	t *testing.T,
	settings mcp.SettingsStore,
	reserved ...string,
) *mcp.Manager {
	t.Helper()
	manager := mcp.New(settings, discardMCPLogger(), reserved...)
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		require.NoError(t, manager.Close(ctx))
	})
	return manager
}

func findMCPServer(t *testing.T, snapshot mcp.Snapshot, id string) mcp.ServerView {
	t.Helper()
	for _, server := range snapshot.Servers {
		if server.ID == id {
			return server
		}
	}
	t.Fatalf("server %q not in snapshot", id)
	return mcp.ServerView{}
}

func waitMCPServerStatus(
	t *testing.T,
	manager *mcp.Manager,
	id string,
	want string,
	timeout time.Duration,
) mcp.ServerView {
	t.Helper()
	deadline := time.Now().Add(timeout)
	var last mcp.ServerView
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

func findMCPTool(t *testing.T, snapshot mcp.Snapshot, serverID, name string) mcp.ToolView {
	t.Helper()
	server := findMCPServer(t, snapshot, serverID)
	for _, tool := range server.Tools {
		if tool.Name == name {
			return tool
		}
	}
	t.Fatalf("tool %q not found on server %q", name, serverID)
	return mcp.ToolView{}
}

func snapshotFromManager(t *testing.T, manager *mcp.Manager) mcp.Snapshot {
	t.Helper()
	snapshot, err := manager.Snapshot(context.Background())
	require.NoError(t, err)
	return snapshot
}

type mcpFlowChatStream struct {
	chunks []convports.ChatChunk
	idx    int
}

func (s *mcpFlowChatStream) Recv() (convports.ChatChunk, error) {
	if s.idx >= len(s.chunks) {
		return convports.ChatChunk{}, io.EOF
	}
	chunk := s.chunks[s.idx]
	s.idx++
	return chunk, nil
}
func (s *mcpFlowChatStream) Close() error { return nil }

type mcpFlowChatModel struct {
	rounds   [][]convports.ChatChunk
	onStream func()
	index    int
}

func (m *mcpFlowChatModel) Stream(context.Context, convports.ChatRequest) (convports.ChatStream, error) {
	if m.onStream != nil {
		m.onStream()
	}
	chunks := m.rounds[m.index]
	if m.index < len(m.rounds)-1 {
		m.index++
	}
	return &mcpFlowChatStream{chunks: chunks}, nil
}
func (m *mcpFlowChatModel) Close() error { return nil }

type mcpFlowFactory struct{ model convports.ChatModel }

func (f mcpFlowFactory) Build(context.Context, engines.ProfileID) (convports.ChatModel, error) {
	return f.model, nil
}

func TestMCPToolsFlowThroughConversationLoopAndRevokeOnSwitch(t *testing.T) {
	tests := []struct {
		name          string
		disableInside bool
		wantError     bool
	}{
		{name: "connected tool executes through loop"},
		{name: "server switch off before call denies execution", disableInside: true, wantError: true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			httpServer, trace := newTestMCPHTTPServer(t, nil, "echo")
			writeTestMCPConfig(t, httpMCPConfig(httpServer.URL+"/mcp", nil))
			settings := newTestMCPSettings()
			manager := newTestMCPManager(t, settings)
			snapshot, err := manager.Reload(context.Background())
			require.NoError(t, err)
			_, err = manager.ConfirmTrust(context.Background(), "remote", findMCPServer(t, snapshot, "remote").Fingerprint)
			require.NoError(t, err)
			waitMCPServerStatus(t, manager, "remote", "connected", 3*time.Second)
			toolID := findMCPTool(t, snapshotFromManager(t, manager), "remote", "echo").ID
			requestsAfterConnect := trace.count()

			model := &mcpFlowChatModel{rounds: [][]convports.ChatChunk{
				{{
					ToolCalls: []convports.ToolCallDelta{{
						Index: 0, ID: "call_1", Name: toolID, ArgumentsDelta: `{"message":"hi"}`,
					}},
					FinishReason: convports.FinishToolCalls,
				}},
				{{TextDelta: "done", FinishReason: convports.FinishStop}},
			}}
			coordinator := toolprefs.New(settings, manager, discardLogger())
			if tc.disableInside {
				model.onStream = func() {
					_, disableErr := coordinator.SetToolsEnabled(context.Background(), false)
					require.NoError(t, disableErr)
				}
			}
			base := tools.NewRegistry[conversationapp.ReplyEvent]()
			registry := newBoundToolRegistry(t, base, manager, settings)
			executor := toolsexecutor.NewExecutor(registry)
			store := newDialogueMemStore()
			svc := conversationapp.NewService(
				store,
				mcpFlowFactory{model: model},
				dialogueProfiles{},
				executor,
				conversationapp.WithLogger(discardLogger()),
			)
			t.Cleanup(func() { require.NoError(t, svc.Shutdown(context.Background())) })
			stream, err := svc.SendMessage(context.Background(), conversationapp.SendMessageCommand{Text: "hi"})
			require.NoError(t, err)
			events := collectConversationEvents(stream)
			require.Equal(t, conversationapp.ReplyDone, events[len(events)-1].Kind)

			page, err := svc.GetHistory(context.Background(), convports.HistoryPageQuery{Limit: 10})
			require.NoError(t, err)
			require.Len(t, page.Messages, 2)
			calls := page.Messages[1].Message.ToolCalls()
			require.Len(t, calls, 1)
			if tc.wantError {
				require.Equal(t, convdomain.ToolCallFailed, calls[0].Status)
				require.True(t, calls[0].IsError)
				require.Contains(t, calls[0].Result, "not available")
				require.Equal(t, requestsAfterConnect, trace.count())
			} else {
				require.Equal(t, convdomain.ToolCallCompleted, calls[0].Status)
				require.False(t, calls[0].IsError)
				require.Contains(t, calls[0].Result, "echo:")
				require.Greater(t, trace.count(), requestsAfterConnect)
			}
		})
	}
}

func TestCombinedRegistryKeepsBuiltInAndMCPToolNamesUnique(t *testing.T) {
	httpServer, _ := newTestMCPHTTPServer(t, nil, "echo")
	writeTestMCPConfig(t, httpMCPConfig(httpServer.URL+"/mcp", nil))
	settings := newTestMCPSettings()
	baseID := "mcp__remote__echo_reserved"
	builtin := &bridgeTestTool{definition: tools.Definition{
		Name:        baseID,
		Parameters:  []byte(`{"type":"object"}`),
		Description: "builtin",
	}}
	base := tools.NewRegistry[conversationapp.ReplyEvent](builtin)
	manager := newTestMCPManager(t, settings, baseID)
	snapshot, err := manager.Reload(context.Background())
	require.NoError(t, err)
	_, err = manager.ConfirmTrust(context.Background(), "remote", findMCPServer(t, snapshot, "remote").Fingerprint)
	require.NoError(t, err)
	waitMCPServerStatus(t, manager, "remote", "connected", 3*time.Second)

	registry := newBoundToolRegistry(t, base, manager, settings)
	definitions := registry.Definitions()
	require.Len(t, definitions, 2)
	require.NotEqual(t, definitions[0].Name, definitions[1].Name)
	_, ok := registry.Lookup(baseID)
	require.False(t, ok, "unbound lookup must not resolve")
	builtinTool, ok := registry.LookupBound(baseID, definitions[0].Binding)
	require.True(t, ok)
	require.Equal(t, "builtin", builtinTool.Definition().Description)
	mcpID := findMCPTool(t, snapshotFromManager(t, manager), "remote", "echo").ID
	require.NotEqual(t, baseID, mcpID)
	mcpDefinition := definitions[1]
	require.Equal(t, mcpID, mcpDefinition.Name)
	mcpTool, ok := registry.LookupBound(mcpDefinition.Name, mcpDefinition.Binding)
	require.True(t, ok)
	require.Equal(t, mcpID, mcpTool.Definition().Name)
	require.NotNil(t, mcpTool.Definition().Metadata)
	require.Equal(t, "mcp", mcpTool.Definition().Metadata.Kind)
	require.Equal(t, "remote", mcpTool.Definition().Metadata.Group)
}

func TestMCPReplyBindingDeniesSameNameReplacement(t *testing.T) {
	serverA, _ := newTestMCPHTTPServer(t, nil, "echo")
	serverB, traceB := newTestMCPHTTPServer(t, nil, "echo")
	path := writeTestMCPConfig(t, httpMCPConfig(serverA.URL+"/mcp", nil))
	settings := newTestMCPSettings()
	manager := newTestMCPManager(t, settings)

	snapshot, err := manager.Reload(context.Background())
	require.NoError(t, err)
	_, err = manager.ConfirmTrust(context.Background(), "remote", findMCPServer(t, snapshot, "remote").Fingerprint)
	require.NoError(t, err)
	waitMCPServerStatus(t, manager, "remote", "connected", 3*time.Second)
	oldToolID := findMCPTool(t, snapshotFromManager(t, manager), "remote", "echo").ID

	combined := newBoundToolRegistry(
		t,
		tools.NewRegistry[conversationapp.ReplyEvent](),
		manager,
		settings,
	)
	oldDefinitions := combined.Definitions()
	require.Len(t, oldDefinitions, 1)
	oldBinding := oldDefinitions[0].Binding
	require.NotEmpty(t, oldBinding)

	var (
		stateMu               sync.Mutex
		replacementErr        error
		replacementToolID     string
		requestsAfterReplaced int
		replaced              bool
	)
	model := &mcpFlowChatModel{rounds: [][]convports.ChatChunk{
		{{
			ToolCalls: []convports.ToolCallDelta{{
				Index: 0, ID: "call_1", Name: oldToolID, ArgumentsDelta: `{}`,
			}},
			FinishReason: convports.FinishToolCalls,
		}},
		{{TextDelta: "done", FinishReason: convports.FinishStop}},
	}}
	model.onStream = func() {
		stateMu.Lock()
		if replaced {
			stateMu.Unlock()
			return
		}
		replaced = true
		stateMu.Unlock()

		ctx := context.Background()
		fail := func(err error) {
			stateMu.Lock()
			if replacementErr == nil {
				replacementErr = err
			}
			stateMu.Unlock()
		}
		if err := os.WriteFile(path, []byte(httpMCPConfig(serverB.URL+"/mcp", nil)), 0o600); err != nil {
			fail(err)
			return
		}
		replacedSnapshot, err := manager.Reload(ctx)
		if err != nil {
			fail(err)
			return
		}
		var newFingerprint string
		for _, server := range replacedSnapshot.Servers {
			if server.ID == "remote" {
				newFingerprint = server.Fingerprint
			}
		}
		if newFingerprint == "" {
			fail(errors.New("replacement server missing"))
			return
		}
		if _, err := manager.ConfirmTrust(ctx, "remote", newFingerprint); err != nil {
			fail(err)
			return
		}
		deadline := time.Now().Add(3 * time.Second)
		for {
			current, err := manager.Snapshot(ctx)
			if err != nil {
				fail(err)
				return
			}
			for _, server := range current.Servers {
				if server.ID != "remote" || server.Status != "connected" {
					continue
				}
				for _, tool := range server.Tools {
					if tool.Name == "echo" {
						stateMu.Lock()
						replacementToolID = tool.ID
						requestsAfterReplaced = traceB.count()
						stateMu.Unlock()
						return
					}
				}
			}
			if time.Now().After(deadline) {
				fail(errors.New("replacement server did not connect"))
				return
			}
			time.Sleep(10 * time.Millisecond)
		}
	}

	executor := toolsexecutor.NewExecutor(combined)
	store := newDialogueMemStore()
	svc := conversationapp.NewService(
		store,
		mcpFlowFactory{model: model},
		dialogueProfiles{},
		executor,
		conversationapp.WithLogger(discardLogger()),
	)
	t.Cleanup(func() { require.NoError(t, svc.Shutdown(context.Background())) })
	stream, err := svc.SendMessage(context.Background(), conversationapp.SendMessageCommand{Text: "hi"})
	require.NoError(t, err)
	events := collectConversationEvents(stream)
	require.Equal(t, conversationapp.ReplyDone, events[len(events)-1].Kind)

	stateMu.Lock()
	gotErr := replacementErr
	gotToolID := replacementToolID
	baseline := requestsAfterReplaced
	stateMu.Unlock()
	require.NoError(t, gotErr)
	require.Equal(t, oldToolID, gotToolID, "stable tool id must not change across replacement")
	require.Equal(t, baseline, traceB.count(), "stale reply must not dispatch to replacement server")

	page, err := svc.GetHistory(context.Background(), convports.HistoryPageQuery{Limit: 10})
	require.NoError(t, err)
	require.Len(t, page.Messages, 2)
	calls := page.Messages[1].Message.ToolCalls()
	require.Len(t, calls, 1)
	require.Equal(t, convdomain.ToolCallFailed, calls[0].Status)
	require.True(t, calls[0].IsError)
	require.Contains(t, calls[0].Result, "not available")

	newDefinitions := combined.Definitions()
	require.Len(t, newDefinitions, 1)
	require.Equal(t, oldToolID, newDefinitions[0].Name)
	require.NotEqual(t, oldBinding, newDefinitions[0].Binding)
	_, ok := combined.LookupBound(oldToolID, oldBinding)
	require.False(t, ok)
	_, ok = combined.LookupBound(oldToolID, newDefinitions[0].Binding)
	require.True(t, ok)
}

func TestCombinedRegistryGlobalDisablesBuiltInsAndInvalidatesBinding(t *testing.T) {
	settings := newTestMCPSettings()
	manager := newTestMCPManager(t, settings)
	executed := 0
	builtin := &bridgeTestTool{
		definition: tools.Definition{
			Name:       "builtin",
			Parameters: []byte(`{"type":"object"}`),
		},
		execute: func(context.Context, tools.Call) (tools.Result[conversationapp.ReplyEvent], error) {
			executed++
			return tools.Result[conversationapp.ReplyEvent]{Content: `{"ok":true}`}, nil
		},
	}
	base := tools.NewRegistry[conversationapp.ReplyEvent](builtin)
	registry := newBoundToolRegistry(t, base, manager, settings)
	coordinator := toolprefs.New(settings, manager, discardLogger())

	definitions := registry.Definitions()
	require.Len(t, definitions, 1)
	firstBinding := definitions[0].Binding
	require.NotEmpty(t, firstBinding)
	_, ok := registry.LookupBound("builtin", firstBinding)
	require.True(t, ok)
	_, ok = registry.LookupBound("builtin", "wrong")
	require.False(t, ok)
	_, ok = registry.Lookup("builtin")
	require.False(t, ok, "unbound lookup must not resolve")

	_, err := coordinator.SetToolsEnabled(context.Background(), false)
	require.NoError(t, err)
	require.Empty(t, registry.Definitions())
	_, ok = registry.LookupBound("builtin", firstBinding)
	require.False(t, ok)
	result := tools.Execute(context.Background(), registry, tools.Call{
		Name: "builtin", Arguments: `{}`, Binding: firstBinding,
	})
	require.True(t, result.IsError)
	require.Zero(t, executed)

	_, err = coordinator.SetToolsEnabled(context.Background(), true)
	require.NoError(t, err)
	definitions = registry.Definitions()
	require.Len(t, definitions, 1)
	secondBinding := definitions[0].Binding
	require.NotEqual(t, firstBinding, secondBinding)
	_, ok = registry.LookupBound("builtin", firstBinding)
	require.False(t, ok)
	_, ok = registry.LookupBound("builtin", secondBinding)
	require.True(t, ok)
	result = tools.Execute(context.Background(), registry, tools.Call{
		Name: "builtin", Arguments: `{}`, Binding: firstBinding,
	})
	require.True(t, result.IsError)
	require.Zero(t, executed)
	result = tools.Execute(context.Background(), registry, tools.Call{
		Name: "builtin", Arguments: `{}`, Binding: secondBinding,
	})
	require.False(t, result.IsError)
	require.Equal(t, 1, executed)
}

func TestMCPUIMappingSuppressesLeaksInUIAndToolErrors(t *testing.T) {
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
	settings := newTestMCPSettings()
	manager := newTestMCPManager(t, settings)
	snapshot, err := manager.Reload(context.Background())
	require.NoError(t, err)
	server := findMCPServer(t, snapshot, "remote")
	require.Equal(t, connectionServer.URL+"/mcp", server.URL)
	requireNotContainsAll(t, mustJSON(t, snapshot), leaks...)
	uiAdapter := mcpui.New(manager)
	initialUI, err := uiAdapter.Snapshot(context.Background())
	require.NoError(t, err)
	requireNotContainsAll(t, mustJSON(t, initialUI), leaks...)
	_, err = manager.ConfirmTrust(context.Background(), "remote", server.Fingerprint)
	require.NoError(t, err)
	failed := waitMCPServerStatus(t, manager, "remote", "error", 3*time.Second)
	require.Equal(t, "mcp: connection failed", failed.Error)
	uiSnapshot, err := uiAdapter.Snapshot(context.Background())
	require.NoError(t, err)
	requireNotContainsAll(t, mustJSON(t, uiSnapshot), leaks...)
	require.NotContains(t, findMCPServer(t, snapshotFromManager(t, manager), "remote").URL, "?")
	require.NotContains(t, uiSnapshot.Servers[0].Description.URL, "?")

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
	combined := newBoundToolRegistry(
		t,
		tools.NewRegistry[conversationapp.ReplyEvent](),
		leakManager,
		leakSettings,
	)
	definitions := combined.Definitions()
	bindings := make(map[string]string, len(definitions))
	for _, definition := range definitions {
		bindings[definition.Name] = definition.Binding
	}
	toolsByRawName := map[string]string{}
	for _, tool := range findMCPServer(t, snapshotFromManager(t, leakManager), "remote").Tools {
		toolsByRawName[tool.Name] = tool.ID
	}
	for _, rawName := range []string{"leak", "crash"} {
		toolID := toolsByRawName[rawName]
		require.NotEmpty(t, toolID)
		result := tools.Execute(context.Background(), combined, tools.Call{
			Name:      toolID,
			Arguments: `{}`,
			Binding:   bindings[toolID],
		})
		require.True(t, result.IsError)
		require.Contains(t, result.Content, "mcp:")
		requireNotContainsAll(t, result.Content, leaks...)
	}

	leakToolID := toolsByRawName["leak"]
	model := &mcpFlowChatModel{rounds: [][]convports.ChatChunk{
		{{
			ToolCalls: []convports.ToolCallDelta{{
				Index: 0, ID: "call_1", Name: leakToolID, ArgumentsDelta: `{}`,
			}},
			FinishReason: convports.FinishToolCalls,
		}},
		{{TextDelta: "done", FinishReason: convports.FinishStop}},
	}}
	svc := conversationapp.NewService(
		newDialogueMemStore(),
		mcpFlowFactory{model: model},
		dialogueProfiles{},
		toolsexecutor.NewExecutor(combined),
		conversationapp.WithLogger(discardLogger()),
	)
	t.Cleanup(func() { require.NoError(t, svc.Shutdown(context.Background())) })
	stream, err := svc.SendMessage(context.Background(), conversationapp.SendMessageCommand{Text: "hi"})
	require.NoError(t, err)
	events := collectConversationEvents(stream)
	require.Equal(t, conversationapp.ReplyDone, events[len(events)-1].Kind)
	page, err := svc.GetHistory(context.Background(), convports.HistoryPageQuery{Limit: 10})
	require.NoError(t, err)
	require.Len(t, page.Messages, 2)
	calls := page.Messages[1].Message.ToolCalls()
	require.Len(t, calls, 1)
	require.Equal(t, convdomain.ToolCallFailed, calls[0].Status)
	require.True(t, calls[0].IsError)
	requireNotContainsAll(t, calls[0].Result, leaks...)
}

func requireNotContainsAll(t *testing.T, value string, leaks ...string) {
	t.Helper()
	for _, leak := range leaks {
		if leak != "" {
			require.NotContains(t, value, leak)
		}
	}
}

func mustJSON(t *testing.T, value any) string {
	t.Helper()
	data, err := json.Marshal(value)
	require.NoError(t, err)
	return string(data)
}
