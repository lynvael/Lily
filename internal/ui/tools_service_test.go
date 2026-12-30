package ui_test

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/lynvael/Lily/internal/ui"
)

type fakeToolsBackend struct {
	enabled   bool
	committed bool
	getErr    error
	setErr    error
	sets      []bool
}

func (f *fakeToolsBackend) GetToolsEnabled(context.Context) (bool, error) {
	return f.enabled, f.getErr
}

func (f *fakeToolsBackend) SetToolsEnabled(_ context.Context, enabled bool) (bool, error) {
	f.sets = append(f.sets, enabled)
	if f.setErr != nil {
		return false, f.setErr
	}
	return f.committed, nil
}

func TestToolsServiceDelegatesAndReturnsCommittedValue(t *testing.T) {
	backend := &fakeToolsBackend{enabled: true, committed: true}
	svc := ui.NewToolsService(backend)

	enabled, err := svc.GetToolsEnabled()
	require.NoError(t, err)
	require.True(t, enabled)

	committed, err := svc.SetToolsEnabled(false)
	require.NoError(t, err)
	require.True(t, committed, "service must return the backend's committed value")
	require.Equal(t, []bool{false}, backend.sets)
}

func TestToolsServiceWrapsErrors(t *testing.T) {
	boom := errors.New("boom")
	svc := ui.NewToolsService(&fakeToolsBackend{getErr: boom, setErr: boom})

	_, err := svc.GetToolsEnabled()
	require.ErrorIs(t, err, boom)
	require.ErrorContains(t, err, "ui: get tools enabled")

	_, err = svc.SetToolsEnabled(true)
	require.ErrorIs(t, err, boom)
	require.ErrorContains(t, err, "ui: set tools enabled")
}
