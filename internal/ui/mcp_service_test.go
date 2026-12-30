package ui_test

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/require"

	settingsdomain "github.com/lynvael/Lily/internal/settings/domain"
	"github.com/lynvael/Lily/internal/ui"
)

type fakeMCPBackend struct {
	snapshot     ui.MCPSnapshot
	err          error
	calls        []string
	lastID       string
	lastFinger   string
	lastToolID   string
	lastEnabled  bool
	snapshotCall int
	reloadCall   int
}

func (f *fakeMCPBackend) record(call string) {
	f.calls = append(f.calls, call)
}

func (f *fakeMCPBackend) Snapshot(context.Context) (ui.MCPSnapshot, error) {
	f.snapshotCall++
	f.record("snapshot")
	return f.snapshot, f.err
}
func (f *fakeMCPBackend) Reload(context.Context) (ui.MCPSnapshot, error) {
	f.reloadCall++
	f.record("reload")
	return f.snapshot, f.err
}
func (f *fakeMCPBackend) ConfirmTrust(_ context.Context, id, fingerprint string) (ui.MCPSnapshot, error) {
	f.record("confirm")
	f.lastID = id
	f.lastFinger = fingerprint
	return f.snapshot, f.err
}
func (f *fakeMCPBackend) Reconnect(_ context.Context, id string) (ui.MCPSnapshot, error) {
	f.record("reconnect")
	f.lastID = id
	return f.snapshot, f.err
}
func (f *fakeMCPBackend) SetEnabled(_ context.Context, enabled bool) (ui.MCPSnapshot, error) {
	f.record("setEnabled")
	f.lastEnabled = enabled
	return f.snapshot, f.err
}
func (f *fakeMCPBackend) SetServerEnabled(_ context.Context, id string, enabled bool) (ui.MCPSnapshot, error) {
	f.record("setServerEnabled")
	f.lastID = id
	f.lastEnabled = enabled
	return f.snapshot, f.err
}
func (f *fakeMCPBackend) SetToolEnabled(_ context.Context, toolID string, enabled bool) (ui.MCPSnapshot, error) {
	f.record("setToolEnabled")
	f.lastToolID = toolID
	f.lastEnabled = enabled
	return f.snapshot, f.err
}

func TestMCPServiceDelegatesAndNormalizesSnapshot(t *testing.T) {
	backend := &fakeMCPBackend{snapshot: ui.MCPSnapshot{
		GlobalEnabled: true,
		Servers: []ui.MCPServer{{
			ID:     "local",
			Status: ui.MCPServerStatusUntrusted,
		}},
	}}
	svc := ui.NewMCPService(backend)

	got, err := svc.GetMCPServers()
	require.NoError(t, err)
	require.Equal(t, 1, backend.snapshotCall)
	require.NotNil(t, got.Servers)
	require.NotNil(t, got.Servers[0].Tools)
	require.NotNil(t, got.Servers[0].Description.Args)
	require.NotNil(t, got.Servers[0].Description.EnvKeys)
	require.NotNil(t, got.Servers[0].Description.HeaderKeys)

	_, err = svc.ReloadMCP()
	require.NoError(t, err)
	require.Equal(t, 1, backend.reloadCall)

	_, err = svc.ConfirmMCPTrust(" local ", " fp ")
	require.NoError(t, err)
	require.Equal(t, "local", backend.lastID)
	require.Equal(t, "fp", backend.lastFinger)

	_, err = svc.ReconnectMCP("local")
	require.NoError(t, err)
	require.Equal(t, "reconnect", backend.calls[len(backend.calls)-1])

	_, err = svc.SetMCPEnabled(false)
	require.NoError(t, err)
	require.False(t, backend.lastEnabled)

	_, err = svc.SetMCPServerEnabled("local", false)
	require.NoError(t, err)
	require.Equal(t, "local", backend.lastID)
	require.False(t, backend.lastEnabled)

	_, err = svc.SetMCPToolEnabled("mcp__local__tool_12345678", true)
	require.NoError(t, err)
	require.Equal(t, "mcp__local__tool_12345678", backend.lastToolID)
	require.True(t, backend.lastEnabled)

	require.Equal(t, []string{
		"snapshot", "reload", "confirm", "reconnect",
		"setEnabled", "setServerEnabled", "setToolEnabled",
	}, backend.calls)
}

func TestMCPServiceValidatesInputAndWrapsErrors(t *testing.T) {
	boom := errors.New("boom")
	backend := &fakeMCPBackend{err: boom}
	svc := ui.NewMCPService(backend)

	_, err := svc.GetMCPServers()
	require.ErrorIs(t, err, boom)
	_, err = svc.ReloadMCP()
	require.ErrorIs(t, err, boom)
	callsBefore := len(backend.calls)

	_, err = svc.ConfirmMCPTrust("", "fp")
	require.ErrorIs(t, err, ui.ErrInvalidMCPRequest)
	_, err = svc.ConfirmMCPTrust("local", " ")
	require.ErrorIs(t, err, ui.ErrInvalidMCPRequest)
	_, err = svc.ReconnectMCP(" ")
	require.ErrorIs(t, err, ui.ErrInvalidMCPRequest)
	_, err = svc.SetMCPServerEnabled("", true)
	require.ErrorIs(t, err, ui.ErrInvalidMCPRequest)
	_, err = svc.SetMCPToolEnabled("", true)
	require.ErrorIs(t, err, ui.ErrInvalidMCPRequest)
	require.Len(t, backend.calls, callsBefore)

	_, err = svc.ConfirmMCPTrust("local", "fp")
	require.ErrorIs(t, err, boom)
}

type fakeInstructionsBackend struct {
	instructions []settingsdomain.Instruction
	err          error
	lastID       string
	lastOrder    []string
}

func (f *fakeInstructionsBackend) ListInstructions(context.Context) ([]settingsdomain.Instruction, error) {
	return f.instructions, f.err
}
func (f *fakeInstructionsBackend) CreateInstruction(_ context.Context, name, content string, enabled bool) (settingsdomain.Instruction, error) {
	if f.err != nil {
		return settingsdomain.Instruction{}, f.err
	}
	created := settingsdomain.Instruction{ID: "ins_1", Name: name, Content: content, Enabled: enabled}
	f.instructions = append(f.instructions, created)
	return created, nil
}
func (f *fakeInstructionsBackend) UpdateInstruction(_ context.Context, id, name, content string, enabled bool) error {
	f.lastID = id
	if f.err != nil {
		return f.err
	}
	for i := range f.instructions {
		if f.instructions[i].ID == id {
			f.instructions[i].Name = name
			f.instructions[i].Content = content
			f.instructions[i].Enabled = enabled
			return nil
		}
	}
	return settingsdomain.ErrInstructionNotFound
}
func (f *fakeInstructionsBackend) DeleteInstruction(_ context.Context, id string) error {
	f.lastID = id
	return f.err
}
func (f *fakeInstructionsBackend) ReorderInstructions(_ context.Context, ids []string) error {
	f.lastOrder = append([]string(nil), ids...)
	return f.err
}

func TestInstructionsServiceCRUD(t *testing.T) {
	backend := &fakeInstructionsBackend{}
	svc := ui.NewInstructionsService(backend)

	created, err := svc.CreateInstruction("First", "One", true)
	require.NoError(t, err)
	require.Equal(t, []ui.SystemInstruction{{
		ID: "ins_1", Name: "First", Content: "One", Enabled: true,
	}}, created)

	_, err = svc.UpdateInstruction("ins_1", "Updated", "Two", false)
	require.NoError(t, err)
	require.Equal(t, "ins_1", backend.lastID)
	got, err := svc.GetInstructions()
	require.NoError(t, err)
	require.Equal(t, "Updated", got[0].Name)
	require.False(t, got[0].Enabled)

	_, err = svc.ReorderInstructions([]string{"ins_1"})
	require.NoError(t, err)
	require.Equal(t, []string{"ins_1"}, backend.lastOrder)

	_, err = svc.DeleteInstruction("ins_1")
	require.NoError(t, err)
	require.Equal(t, "ins_1", backend.lastID)

	_, err = svc.UpdateInstruction(" ", "x", "y", true)
	require.ErrorIs(t, err, ui.ErrInvalidInstructionRequest)
	_, err = svc.DeleteInstruction("")
	require.ErrorIs(t, err, ui.ErrInvalidInstructionRequest)

	backend.err = errors.New("boom")
	_, err = svc.CreateInstruction("n", "c", true)
	require.ErrorIs(t, err, backend.err)
	_, err = svc.GetInstructions()
	require.ErrorIs(t, err, backend.err)
}
