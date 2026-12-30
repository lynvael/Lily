package toolprefs

import (
	"context"
	"errors"
	"log/slog"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	settingsdomain "github.com/lynvael/Lily/internal/settings/domain"
)

type fakeStore struct {
	mu        sync.Mutex
	access    settingsdomain.ToolsAccess
	loaded    bool
	updateErr error
	updates   []bool
	block     chan struct{}
	entered   chan struct{}
}

func (s *fakeStore) UpdateToolsEnabled(_ context.Context, enabled bool) error {
	s.mu.Lock()
	entered, block := s.entered, s.block
	s.mu.Unlock()
	if entered != nil {
		select {
		case entered <- struct{}{}:
		default:
		}
	}
	if block != nil {
		<-block
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.updates = append(s.updates, enabled)
	if s.updateErr != nil {
		return s.updateErr
	}
	if s.access.Enabled != enabled {
		s.access.Generation++
	}
	s.access.Enabled = enabled
	s.loaded = true
	return nil
}

func (s *fakeStore) ToolsAccessSnapshot() (settingsdomain.ToolsAccess, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.access, s.loaded
}

type fakeReconciler struct {
	mu    sync.Mutex
	calls []string
	err   error
	block chan struct{}
}

func (r *fakeReconciler) ReconcileTools(context.Context) error {
	if r.block != nil {
		<-r.block
	}
	r.mu.Lock()
	r.calls = append(r.calls, "reconcile")
	err := r.err
	r.mu.Unlock()
	return err
}

func TestCoordinatorNotLoadedFailsClosed(t *testing.T) {
	coordinator := New(&fakeStore{}, &fakeReconciler{}, slog.New(slog.DiscardHandler))
	enabled, err := coordinator.GetToolsEnabled(context.Background())
	require.ErrorIs(t, err, ErrNotLoaded)
	require.False(t, enabled)
}

func TestCoordinatorSetReturnsCommittedValueAndReconciles(t *testing.T) {
	store := &fakeStore{
		access: settingsdomain.ToolsAccess{Enabled: true, Generation: 0},
		loaded: true,
	}
	reconciler := &fakeReconciler{}
	coordinator := New(store, reconciler, slog.New(slog.DiscardHandler))

	committed, err := coordinator.SetToolsEnabled(context.Background(), false)
	require.NoError(t, err)
	require.False(t, committed)
	require.Equal(t, []bool{false}, store.updates)
	require.Equal(t, []string{"reconcile"}, reconciler.calls)
	enabled, err := coordinator.GetToolsEnabled(context.Background())
	require.NoError(t, err)
	require.False(t, enabled)
	access, ok := store.ToolsAccessSnapshot()
	require.True(t, ok)
	require.Equal(t, uint64(1), access.Generation)

	// A no-op write succeeds, keeps the generation and still reconciles.
	committed, err = coordinator.SetToolsEnabled(context.Background(), false)
	require.NoError(t, err)
	require.False(t, committed)
	access, _ = store.ToolsAccessSnapshot()
	require.Equal(t, uint64(1), access.Generation)
	require.Len(t, reconciler.calls, 2)
}

func TestCoordinatorFailedSaveLeavesStateAndSkipsReconcile(t *testing.T) {
	store := &fakeStore{
		access:    settingsdomain.ToolsAccess{Enabled: true, Generation: 2},
		loaded:    true,
		updateErr: errors.New("disk full"),
	}
	reconciler := &fakeReconciler{}
	coordinator := New(store, reconciler, slog.New(slog.DiscardHandler))

	committed, err := coordinator.SetToolsEnabled(context.Background(), false)
	require.ErrorContains(t, err, "disk full")
	require.False(t, committed)
	require.Empty(t, reconciler.calls)
	access, ok := store.ToolsAccessSnapshot()
	require.True(t, ok)
	require.True(t, access.Enabled)
	require.Equal(t, uint64(2), access.Generation)
}

func TestCoordinatorReconcileFailureDoesNotFailSave(t *testing.T) {
	store := &fakeStore{access: settingsdomain.ToolsAccess{Enabled: true}, loaded: true}
	reconciler := &fakeReconciler{err: errors.New("mcp refresh failed")}
	coordinator := New(store, reconciler, slog.New(slog.DiscardHandler))

	committed, err := coordinator.SetToolsEnabled(context.Background(), false)
	require.NoError(t, err)
	require.False(t, committed)
	require.Equal(t, []bool{false}, store.updates)
	require.Equal(t, []string{"reconcile"}, reconciler.calls)
}

func TestCoordinatorSerializesWritesAndReconcile(t *testing.T) {
	store := &fakeStore{access: settingsdomain.ToolsAccess{Enabled: true}, loaded: true}
	entered := make(chan struct{}, 1)
	block := make(chan struct{})
	store.entered = entered
	store.block = block
	reconciler := &fakeReconciler{}
	coordinator := New(store, reconciler, slog.New(slog.DiscardHandler))

	firstDone := make(chan error, 1)
	go func() {
		_, err := coordinator.SetToolsEnabled(context.Background(), false)
		firstDone <- err
	}()
	select {
	case <-entered:
	case <-time.After(time.Second):
		t.Fatal("first update did not start")
	}
	secondStarted := make(chan struct{})
	secondDone := make(chan error, 1)
	go func() {
		close(secondStarted)
		_, err := coordinator.SetToolsEnabled(context.Background(), true)
		secondDone <- err
	}()
	<-secondStarted
	time.Sleep(20 * time.Millisecond)
	select {
	case <-entered:
		t.Fatal("second update entered the store while the first was blocked")
	default:
	}
	close(block)
	require.NoError(t, <-firstDone)
	require.NoError(t, <-secondDone)
	store.mu.Lock()
	require.Equal(t, []bool{false, true}, store.updates)
	store.mu.Unlock()
	require.Equal(t, []string{"reconcile", "reconcile"}, reconciler.calls)
}
