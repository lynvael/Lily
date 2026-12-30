package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/lynvael/Lily/internal/platform/config"
	settingsdomain "github.com/lynvael/Lily/internal/settings/domain"
)

const mcpMaxTotalTools = 256

var (
	errMCPUnknownServer        = errors.New("bootstrap: mcp: unknown server")
	errMCPNoValidConfiguration = errors.New("bootstrap: mcp: server has no valid configuration")
	errMCPFingerprintMismatch  = errors.New("bootstrap: mcp: server configuration changed; review the current version")
	errMCPToolUnknown          = errors.New("bootstrap: mcp: unknown tool")
	errMCPNotAvailable         = errors.New("bootstrap: mcp: tool is not available")
	errMCPClosed               = errors.New("bootstrap: mcp: manager is closed")
	errMCPArgumentsTooLarge    = errors.New("mcp: arguments too large")
	errMCPInvalidArguments     = errors.New("mcp: invalid arguments")
	errMCPUnsupportedInput     = errors.New("mcp: tool call requires unsupported input")
	errMCPToolReturnedError    = errors.New("mcp: tool returned an error")
)

type SettingsStore interface {
	MCPPreferencesSnapshot() (settingsdomain.MCPPreferences, bool)
	UpdateMCPEnabled(ctx context.Context, enabled bool) error
	SetMCPServerEnabled(ctx context.Context, id string, enabled bool) error
	SetMCPToolEnabled(ctx context.Context, toolID string, enabled bool) error
	SetMCPTrust(ctx context.Context, id, fingerprint string) error
	DeleteMCPTrust(ctx context.Context, id string) error
}

type mcpRuntimeStatus string

const (
	mcpRuntimeIdle       mcpRuntimeStatus = "idle"
	mcpRuntimeConnecting mcpRuntimeStatus = "connecting"
	mcpRuntimeConnected  mcpRuntimeStatus = "connected"
	mcpRuntimeError      mcpRuntimeStatus = "error"
)

type option func(*Manager)

func withReservedToolNames(names []string) option {
	return func(m *Manager) {
		m.reserved = make(map[string]struct{}, len(names))
		for _, name := range names {
			if name != "" {
				m.reserved[name] = struct{}{}
			}
		}
	}
}

func withTimeouts(connect, list, call time.Duration) option {
	return func(m *Manager) {
		if connect > 0 {
			m.connectTimeout = connect
		}
		if list > 0 {
			m.listTimeout = list
		}
		if call > 0 {
			m.callTimeout = call
		}
	}
}

// Definition is one offered MCP tool in the current authorization snapshot.
type Definition struct {
	Name        string
	Description string
	Parameters  json.RawMessage
	Binding     string
	Label       string
	Group       string
}

// Call is one model-requested tool call carrying the reply's instance binding.
type Call struct {
	ID        string
	Name      string
	Arguments string
	Binding   string
}

// Result is the model-facing outcome of one successful MCP tool call.
type Result struct {
	Content string
	IsError bool
}

type mcpServerState struct {
	id          string
	spec        *config.MCPServer
	fingerprint string
	configError string
	status      mcpRuntimeStatus
	lastError   string
	session     *mcpsdk.ClientSession
	cancel      context.CancelFunc
	gen         uint64
	instance    uint64
	tools       []mcpRawTool
}

type Manager struct {
	mu             sync.Mutex
	trustMu        sync.Mutex
	settings       SettingsStore
	logger         *slog.Logger
	reserved       map[string]struct{}
	connectTimeout time.Duration
	listTimeout    time.Duration
	callTimeout    time.Duration

	rootCtx    context.Context
	cancel     context.CancelFunc
	wg         sync.WaitGroup
	loadConfig func() ([]config.MCPServerEntry, error)

	servers         map[string]*mcpServerState
	instanceSeq     uint64
	globalSeq       uint64
	revokedTrust    map[string]map[string]struct{}
	revocationError string
	reloadError     string
	closed          bool
	closeOnce       sync.Once
}

// New creates the MCP runtime manager for one application lifetime.
func New(settings SettingsStore, logger *slog.Logger, reservedToolNames ...string) *Manager {
	return newManager(settings, logger, withReservedToolNames(reservedToolNames))
}

func newManager(
	settings SettingsStore,
	logger *slog.Logger,
	opts ...option,
) *Manager {
	if logger == nil {
		logger = slog.Default()
	}
	rootCtx, cancel := context.WithCancel(context.Background())
	m := &Manager{
		settings:       settings,
		logger:         logger,
		loadConfig:     config.LoadMCPServers,
		reserved:       map[string]struct{}{},
		connectTimeout: mcpConnectTimeout,
		listTimeout:    mcpListToolsTimeout,
		callTimeout:    mcpCallTimeout,
		rootCtx:        rootCtx,
		cancel:         cancel,
		servers:        map[string]*mcpServerState{},
		revokedTrust:   map[string]map[string]struct{}{},
	}
	for _, opt := range opts {
		if opt != nil {
			opt(m)
		}
	}
	return m
}

func (m *Manager) Start(ctx context.Context) error {
	_, err := m.Reload(ctx)
	return err
}

func (m *Manager) Reload(ctx context.Context) (Snapshot, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	m.trustMu.Lock()
	defer m.trustMu.Unlock()
	entries, loadErr := m.loadConfig()
	if loadErr != nil {
		message := cleanLocalMCPError(loadErr)
		m.mu.Lock()
		if !m.closed {
			m.reloadError = message
		}
		m.mu.Unlock()
		m.retryRevokedTrust(ctx)
		m.logger.Warn("bootstrap: reload MCP configuration", "error", message)
		return m.Snapshot(ctx)
	}

	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		return Snapshot{}, errMCPClosed
	}
	entriesByID := make(map[string]config.MCPServerEntry, len(entries))
	for _, entry := range entries {
		entriesByID[entry.ID] = entry
	}
	for id, state := range m.servers {
		if _, ok := entriesByID[id]; ok {
			continue
		}
		m.revokeTrustLocked(id, state.fingerprint)
		m.stopSessionLocked(state)
		delete(m.servers, id)
	}
	for _, entry := range entries {
		existing := m.servers[entry.ID]
		if entry.Err != nil {
			message := cleanLocalMCPError(entry.Err)
			if existing != nil && existing.spec != nil {
				existing.configError = message
				continue
			}
			if existing == nil {
				existing = &mcpServerState{id: entry.ID, status: mcpRuntimeIdle}
				m.servers[entry.ID] = existing
			} else {
				m.revokeTrustLocked(entry.ID, existing.fingerprint)
				m.stopSessionLocked(existing)
				existing.tools = nil
				existing.lastError = ""
			}
			existing.spec = nil
			existing.fingerprint = ""
			existing.configError = message
			continue
		}
		spec := entry.Server
		fingerprint := spec.Fingerprint()
		if existing == nil {
			m.servers[entry.ID] = &mcpServerState{
				id:          entry.ID,
				spec:        spec,
				fingerprint: fingerprint,
				status:      mcpRuntimeIdle,
			}
			continue
		}
		if existing.spec != nil && existing.fingerprint == fingerprint {
			existing.configError = ""
			continue
		}
		if existing.spec != nil {
			m.revokeTrustLocked(entry.ID, existing.fingerprint)
			m.stopSessionLocked(existing)
			existing.tools = nil
		}
		existing.spec = spec
		existing.fingerprint = fingerprint
		existing.configError = ""
		existing.lastError = ""
		if existing.status != mcpRuntimeIdle {
			existing.status = mcpRuntimeIdle
		}
	}
	m.reloadError = ""
	m.mu.Unlock()

	m.retryRevokedTrust(ctx)
	m.reconcileRuntime()
	return m.Snapshot(ctx)
}

func (m *Manager) Snapshot(ctx context.Context) (Snapshot, error) {
	_ = ctx
	prefs, ok := m.settings.MCPPreferencesSnapshot()
	if !ok {
		return Snapshot{}, errors.New("bootstrap: mcp: settings not loaded")
	}
	active := m.authorizedTools(prefs)
	activeByServer := make(map[string]map[string]struct{})
	for _, ref := range active {
		if activeByServer[ref.serverID] == nil {
			activeByServer[ref.serverID] = map[string]struct{}{}
		}
		activeByServer[ref.serverID][ref.toolID] = struct{}{}
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	ids := make([]string, 0, len(m.servers))
	for id := range m.servers {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	reloadError := m.reloadError
	switch {
	case reloadError == "":
		reloadError = m.revocationError
	case m.revocationError != "":
		reloadError += "; " + m.revocationError
	}
	snapshot := Snapshot{
		GlobalEnabled: prefs.Enabled,
		ReloadError:   reloadError,
		Servers:       make([]ServerView, 0, len(ids)),
	}
	for _, id := range ids {
		state := m.servers[id]
		view := ServerView{
			ID:          id,
			Enabled:     prefs.ServerEnabled(id),
			ConfigError: state.configError,
			Args:        []string{},
			EnvKeys:     []string{},
			HeaderKeys:  []string{},
			Tools:       []ToolView{},
		}
		valid := state.spec != nil
		if valid {
			view.Type = state.spec.Type()
			view.Fingerprint = state.fingerprint
			view.Command = state.spec.Command()
			view.Args = state.spec.Args()
			view.EnvKeys = state.spec.EnvKeys()
			view.URL = safeMCPEndpoint(state.spec.URL())
			view.HeaderKeys = state.spec.HeaderKeys()
		}
		view.Trusted = valid && m.trustedLocked(prefs, id, state.fingerprint)
		switch {
		case !valid:
			view.Status = "invalid"
			view.Error = state.configError
		case !view.Trusted:
			view.Status = "untrusted"
			view.Error = state.lastError
		case !prefs.Enabled || !view.Enabled:
			view.Status = "disabled"
			view.Error = state.lastError
		case state.status == mcpRuntimeError:
			view.Status = "error"
			view.Error = state.lastError
		case state.status == mcpRuntimeConnected && state.session != nil:
			view.Status = "connected"
		default:
			view.Status = "connecting"
		}
		view.Active = view.Status == "connected"
		if valid {
			serverActive := activeByServer[id]
			for _, raw := range state.tools {
				toolID := mcpToolName(id, raw.name, m.reserved)
				_, isActive := serverActive[toolID]
				view.Tools = append(view.Tools, ToolView{
					ID:          toolID,
					Name:        raw.name,
					Title:       raw.title,
					Description: raw.description,
					Enabled:     prefs.ToolEnabled(toolID),
					Available:   isActive && view.Active,
				})
			}
		}
		snapshot.Servers = append(snapshot.Servers, view)
	}
	return snapshot, nil
}

func (m *Manager) ConfirmTrust(ctx context.Context, id, fingerprint string) (Snapshot, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	id = strings.TrimSpace(id)
	fingerprint = strings.TrimSpace(fingerprint)
	if id == "" || fingerprint == "" {
		return Snapshot{}, errMCPFingerprintMismatch
	}

	m.trustMu.Lock()
	defer m.trustMu.Unlock()
	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		return Snapshot{}, errMCPClosed
	}
	state := m.servers[id]
	if state == nil {
		m.mu.Unlock()
		return Snapshot{}, errMCPUnknownServer
	}
	if state.spec == nil {
		m.mu.Unlock()
		return Snapshot{}, errMCPNoValidConfiguration
	}
	if state.fingerprint != fingerprint {
		m.mu.Unlock()
		return Snapshot{}, errMCPFingerprintMismatch
	}
	m.mu.Unlock()
	if err := m.settings.SetMCPTrust(ctx, id, fingerprint); err != nil {
		return Snapshot{}, fmt.Errorf("bootstrap: mcp: save trust: %w", err)
	}
	m.mu.Lock()
	if revoked := m.revokedTrust[id]; revoked != nil {
		delete(revoked, fingerprint)
		if len(revoked) == 0 {
			delete(m.revokedTrust, id)
		}
	}
	m.mu.Unlock()
	m.retryRevokedTrust(ctx)
	m.reconcileRuntime()
	return m.Snapshot(ctx)
}

func (m *Manager) SetEnabled(ctx context.Context, enabled bool) (Snapshot, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	before, beforeOK := m.settings.MCPPreferencesSnapshot()
	if err := m.settings.UpdateMCPEnabled(ctx, enabled); err != nil {
		return Snapshot{}, fmt.Errorf("bootstrap: mcp: save enabled switch: %w", err)
	}
	if !beforeOK || before.Enabled != enabled {
		m.mu.Lock()
		m.globalSeq++
		m.mu.Unlock()
	}
	m.reconcileRuntime()
	return m.Snapshot(ctx)
}

func (m *Manager) SetServerEnabled(ctx context.Context, id string, enabled bool) (Snapshot, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	id = strings.TrimSpace(id)
	m.mu.Lock()
	_, exists := m.servers[id]
	m.mu.Unlock()
	if !exists {
		return Snapshot{}, errMCPUnknownServer
	}
	if err := m.settings.SetMCPServerEnabled(ctx, id, enabled); err != nil {
		return Snapshot{}, fmt.Errorf("bootstrap: mcp: save server switch: %w", err)
	}
	m.reconcileRuntime()
	return m.Snapshot(ctx)
}

func (m *Manager) SetToolEnabled(ctx context.Context, toolID string, enabled bool) (Snapshot, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	toolID = strings.TrimSpace(toolID)
	if _, ok := m.settings.MCPPreferencesSnapshot(); !ok {
		return Snapshot{}, errors.New("bootstrap: mcp: settings not loaded")
	}
	if !m.knownTool(toolID) {
		return Snapshot{}, errMCPToolUnknown
	}
	if err := m.settings.SetMCPToolEnabled(ctx, toolID, enabled); err != nil {
		return Snapshot{}, fmt.Errorf("bootstrap: mcp: save tool switch: %w", err)
	}
	return m.Snapshot(ctx)
}

func (m *Manager) Reconnect(ctx context.Context, id string) (Snapshot, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	id = strings.TrimSpace(id)
	prefs, ok := m.settings.MCPPreferencesSnapshot()
	if !ok {
		return Snapshot{}, errors.New("bootstrap: mcp: settings not loaded")
	}
	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		return Snapshot{}, errMCPClosed
	}
	state := m.servers[id]
	if state == nil {
		m.mu.Unlock()
		return Snapshot{}, errMCPUnknownServer
	}
	if state.spec == nil {
		m.mu.Unlock()
		return Snapshot{}, errMCPNoValidConfiguration
	}
	if !prefs.Enabled || !prefs.ServerEnabled(id) ||
		!m.trustedLocked(prefs, id, state.fingerprint) {
		m.mu.Unlock()
		return m.Snapshot(ctx)
	}
	m.stopSessionLocked(state)
	m.startServerLocked(state)
	m.mu.Unlock()
	return m.Snapshot(ctx)
}

func (m *Manager) Close(ctx context.Context) error {
	if ctx == nil {
		ctx = context.Background()
	}
	m.closeOnce.Do(func() {
		m.mu.Lock()
		m.closed = true
		m.cancel()
		for _, state := range m.servers {
			m.stopSessionLocked(state)
		}
		m.mu.Unlock()
	})
	done := make(chan struct{})
	go func() {
		m.wg.Wait()
		close(done)
	}()
	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (m *Manager) reconcileRuntime() {
	prefs, ok := m.settings.MCPPreferencesSnapshot()
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return
	}
	for id, state := range m.servers {
		if state.spec == nil {
			if state.session != nil || state.status == mcpRuntimeConnecting {
				m.stopSessionLocked(state)
			}
			continue
		}
		shouldRun := ok &&
			prefs.Enabled &&
			prefs.ServerEnabled(id) &&
			m.trustedLocked(prefs, id, state.fingerprint)
		if !shouldRun {
			if state.session != nil || state.status == mcpRuntimeConnecting {
				m.stopSessionLocked(state)
			}
			continue
		}
		if state.status == mcpRuntimeIdle {
			m.startServerLocked(state)
		}
	}
}

func (m *Manager) startServerLocked(state *mcpServerState) {
	if m.closed || state.spec == nil {
		return
	}
	connectCtx, cancel := context.WithCancel(m.rootCtx)
	state.gen++
	gen := state.gen
	state.instance = m.nextInstanceLocked()
	state.status = mcpRuntimeConnecting
	state.lastError = ""
	state.cancel = cancel
	spec := state.spec
	m.wg.Add(1)
	go m.connectServer(state, spec, gen, connectCtx, cancel)
}

func (m *Manager) connectServer(
	state *mcpServerState,
	spec *config.MCPServer,
	gen uint64,
	ctx context.Context,
	cancel context.CancelFunc,
) {
	defer m.wg.Done()
	session, err := connectMCPSession(ctx, m.connectTimeout, spec)
	if err != nil {
		m.finishConnect(state, gen, session, nil, mcpConnectErrorCategory(err))
		cancel()
		return
	}
	listCtx, cancelList := context.WithTimeout(ctx, m.listTimeout)
	tools, err := listMCPTools(listCtx, session)
	cancelList()
	if err != nil {
		if session != nil {
			_ = session.Close()
		}
		m.finishConnect(state, gen, nil, nil, mcpListErrorCategory(err))
		cancel()
		return
	}
	m.finishConnect(state, gen, session, tools, "")
}

func (m *Manager) finishConnect(
	state *mcpServerState,
	gen uint64,
	session *mcpsdk.ClientSession,
	tools []mcpRawTool,
	errMessage string,
) {
	m.mu.Lock()
	defer m.mu.Unlock()
	current := m.servers[state.id]
	if m.closed || current != state || state.gen != gen {
		if session != nil {
			m.closeSessionLocked(session)
		}
		return
	}
	state.cancel = nil
	if errMessage != "" {
		state.session = nil
		state.status = mcpRuntimeError
		state.lastError = errMessage
		m.logger.Warn("bootstrap: MCP server unavailable", "server", state.id, "error", errMessage)
		return
	}
	state.session = session
	state.status = mcpRuntimeConnected
	state.lastError = ""
	state.tools = tools
}

func (m *Manager) stopSessionLocked(state *mcpServerState) {
	state.gen++
	if state.cancel != nil {
		state.cancel()
		state.cancel = nil
	}
	session := state.session
	state.session = nil
	if session != nil {
		m.closeSessionLocked(session)
	}
	state.status = mcpRuntimeIdle
	state.lastError = ""
}

func (m *Manager) closeSessionLocked(session *mcpsdk.ClientSession) {
	if session == nil {
		return
	}
	m.wg.Add(1)
	go func() {
		defer m.wg.Done()
		_ = session.Close()
	}()
}

func (m *Manager) nextInstanceLocked() uint64 {
	m.instanceSeq++
	return m.instanceSeq
}

func (m *Manager) toolBindingLocked(serverID string, state *mcpServerState) string {
	return "mcp:" + serverID + ":" + state.fingerprint + ":" + strconv.FormatUint(state.instance, 10)
}

func (m *Manager) revokeTrustLocked(id, fingerprint string) {
	if id == "" || fingerprint == "" {
		return
	}
	fingerprints := m.revokedTrust[id]
	if fingerprints == nil {
		fingerprints = map[string]struct{}{}
		m.revokedTrust[id] = fingerprints
	}
	fingerprints[fingerprint] = struct{}{}
}

func (m *Manager) trustedLocked(
	prefs settingsdomain.MCPPreferences,
	id, fingerprint string,
) bool {
	if fingerprint == "" || prefs.Trust[id] != fingerprint {
		return false
	}
	if revoked := m.revokedTrust[id]; revoked != nil {
		if _, ok := revoked[fingerprint]; ok {
			return false
		}
	}
	return true
}

func (m *Manager) retryRevokedTrust(ctx context.Context) {
	prefs, ok := m.settings.MCPPreferencesSnapshot()
	if !ok {
		return
	}
	m.mu.Lock()
	ids := make([]string, 0)
	for id, fingerprints := range m.revokedTrust {
		if fingerprint := prefs.Trust[id]; fingerprint != "" {
			if _, revoked := fingerprints[fingerprint]; revoked {
				ids = append(ids, id)
			}
		}
	}
	m.mu.Unlock()
	sort.Strings(ids)
	var failures []string
	for _, id := range ids {
		if err := m.settings.DeleteMCPTrust(ctx, id); err != nil {
			localError := cleanLocalMCPError(err)
			message := fmt.Sprintf("revoke MCP trust for %q: %s", id, localError)
			failures = append(failures, message)
			m.logger.Warn("bootstrap: revoke MCP trust", "server", id, "error", localError)
		}
	}
	m.mu.Lock()
	m.revocationError = strings.Join(failures, "; ")
	m.mu.Unlock()
}

// GlobalAccess reports the global MCP switch and its in-session generation.
func (m *Manager) GlobalAccess() (bool, uint64) {
	if m == nil {
		return true, 0
	}
	prefs, ok := m.settings.MCPPreferencesSnapshot()
	if !ok || !prefs.Enabled {
		return false, 0
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	return true, m.globalSeq
}

type mcpToolRef struct {
	serverID string
	rawName  string
	toolID   string
	binding  string
	def      Definition
}

func (m *Manager) authorizedTools(prefs settingsdomain.MCPPreferences) []mcpToolRef {
	if !prefs.Enabled {
		return nil
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	ids := make([]string, 0, len(m.servers))
	for id := range m.servers {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	refs := make([]mcpToolRef, 0)
	for _, id := range ids {
		state := m.servers[id]
		if state.spec == nil ||
			state.status != mcpRuntimeConnected ||
			state.session == nil ||
			!prefs.ServerEnabled(id) ||
			!m.trustedLocked(prefs, id, state.fingerprint) {
			continue
		}
		binding := m.toolBindingLocked(id, state)
		for _, raw := range state.tools {
			toolID := mcpToolName(id, raw.name, m.reserved)
			if !prefs.ToolEnabled(toolID) {
				continue
			}
			label := raw.title
			if label == "" {
				label = raw.name
			}
			refs = append(refs, mcpToolRef{
				serverID: id,
				rawName:  raw.name,
				toolID:   toolID,
				binding:  binding,
				def: Definition{
					Name:        toolID,
					Description: raw.description,
					Parameters:  raw.parameters,
					Binding:     binding,
					Label:       label,
					Group:       id,
				},
			})
			if len(refs) >= mcpMaxTotalTools {
				return refs
			}
		}
	}
	return refs
}

func (m *Manager) knownTool(toolID string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	for id, state := range m.servers {
		if state.spec == nil {
			continue
		}
		for _, raw := range state.tools {
			if mcpToolName(id, raw.name, m.reserved) == toolID {
				return true
			}
		}
	}
	return false
}

func (m *Manager) Definitions() []Definition {
	prefs, ok := m.settings.MCPPreferencesSnapshot()
	if !ok {
		return nil
	}
	refs := m.authorizedTools(prefs)
	definitions := make([]Definition, 0, len(refs))
	for _, ref := range refs {
		definitions = append(definitions, ref.def)
	}
	return definitions
}

// LookupBound returns the definition whose stable name and instance binding
// match the current authorized snapshot.
func (m *Manager) LookupBound(name, binding string) (Definition, bool) {
	if binding == "" {
		return Definition{}, false
	}
	prefs, ok := m.settings.MCPPreferencesSnapshot()
	if !ok {
		return Definition{}, false
	}
	for _, ref := range m.authorizedTools(prefs) {
		if ref.toolID == name && ref.binding == binding {
			return ref.def, true
		}
	}
	return Definition{}, false
}

// Call revalidates the current authorization and instance binding before
// dispatching one MCP tool call.
func (m *Manager) Call(ctx context.Context, call Call) (Result, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if call.Binding == "" {
		return Result{}, errMCPNotAvailable
	}
	prefs, ok := m.settings.MCPPreferencesSnapshot()
	if !ok || !prefs.Enabled {
		return Result{}, errMCPNotAvailable
	}
	var ref mcpToolRef
	found := false
	for _, candidate := range m.authorizedTools(prefs) {
		if candidate.toolID == call.Name && candidate.binding == call.Binding {
			ref = candidate
			found = true
			break
		}
	}
	if !found {
		return Result{}, errMCPNotAvailable
	}
	if len(call.Arguments) > mcpMaxToolArgumentsBytes {
		return Result{}, errMCPArgumentsTooLarge
	}
	trimmedArguments := strings.TrimSpace(call.Arguments)
	if !strings.HasPrefix(trimmedArguments, "{") || !json.Valid([]byte(trimmedArguments)) {
		return Result{}, errMCPInvalidArguments
	}
	currentPrefs, ok := m.settings.MCPPreferencesSnapshot()
	if !ok ||
		!currentPrefs.Enabled ||
		!currentPrefs.ServerEnabled(ref.serverID) ||
		!currentPrefs.ToolEnabled(ref.toolID) {
		return Result{}, errMCPNotAvailable
	}
	m.mu.Lock()
	state := m.servers[ref.serverID]
	if state == nil ||
		state.spec == nil ||
		state.status != mcpRuntimeConnected ||
		state.session == nil ||
		!m.trustedLocked(currentPrefs, ref.serverID, state.fingerprint) ||
		m.toolBindingLocked(ref.serverID, state) != ref.binding {
		m.mu.Unlock()
		return Result{}, errMCPNotAvailable
	}
	found = false
	for _, raw := range state.tools {
		if raw.name == ref.rawName && mcpToolName(ref.serverID, raw.name, m.reserved) == ref.toolID {
			found = true
			break
		}
	}
	if !found {
		m.mu.Unlock()
		return Result{}, errMCPNotAvailable
	}
	session := state.session
	m.mu.Unlock()

	callCtx, cancel := context.WithTimeout(ctx, m.callTimeout)
	defer cancel()
	result, err := session.CallTool(callCtx, &mcpsdk.CallToolParams{
		Name:      ref.rawName,
		Arguments: json.RawMessage(trimmedArguments),
	})
	if err != nil {
		return Result{}, errors.New(mcpCallErrorCategory(err))
	}
	if result != nil && result.NeedsInput() {
		return Result{}, errMCPUnsupportedInput
	}
	if result != nil && result.IsError {
		return Result{}, errMCPToolReturnedError
	}
	content := mcpCallResultContent(result)
	return Result{
		Content: content,
	}, nil
}

type Snapshot struct {
	GlobalEnabled bool
	ReloadError   string
	Servers       []ServerView
}

type ServerView struct {
	ID          string
	Type        string
	Status      string
	Enabled     bool
	Trusted     bool
	Active      bool
	Fingerprint string
	Command     string
	Args        []string
	EnvKeys     []string
	URL         string
	HeaderKeys  []string
	Tools       []ToolView
	Error       string
	ConfigError string
}

type ToolView struct {
	ID          string
	Name        string
	Title       string
	Description string
	Enabled     bool
	Available   bool
}
